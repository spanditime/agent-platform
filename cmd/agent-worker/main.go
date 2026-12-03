package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/spanditime/agent-platform/internal/adapters/opencode"
	"github.com/spanditime/agent-platform/internal/worker/workspace"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logger.Error("worker failed", "error", err)
		os.Exit(1)
	}
}

type claim struct {
	JobID          string `json:"jobId"`
	AttemptID      string `json:"attemptId"`
	FencingToken   int64  `json:"fencingToken"`
	BaselineCommit string `json:"baselineCommit"`
	RepositoryURL  string `json:"repositoryUrl"`
	GitURL         string `json:"gitURL"`
	GitToken       string `json:"gitToken"`
	GitCommitName  string `json:"gitCommitName"`
	GitCommitEmail string `json:"gitCommitEmail"`
	Model          string `json:"model"`
	ProviderID     string `json:"providerId"`
	InferenceURL   string `json:"inferenceURL"`
	InferenceToken string `json:"inferenceToken"`
	Definition     struct {
		Scope string `json:"scope"`
	} `json:"definition"`
}

var claimHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validateClaim(job claim) error {
	if job.JobID == "" || job.AttemptID == "" || job.FencingToken < 1 || job.BaselineCommit == "" || job.RepositoryURL == "" || job.ProviderID == "" || job.Model == "" || job.Definition.Scope == "" || !claimHex.MatchString(job.InferenceToken) {
		return errors.New("incomplete worker claim")
	}
	if repository, err := url.Parse(job.RepositoryURL); err == nil && (repository.Scheme == "http" || repository.Scheme == "https") {
		gitURL, gitErr := url.Parse(job.GitURL)
		if gitErr != nil || gitURL.Scheme != "http" || gitURL.Hostname() != "127.0.0.1" || !strings.HasPrefix(gitURL.Path, "/v1/git/"+job.AttemptID+"/") || !claimHex.MatchString(job.GitToken) || job.GitCommitName == "" || job.GitCommitEmail == "" {
			return errors.New("incomplete Git claim")
		}
	}
	u, err := url.Parse(job.InferenceURL)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Path != "/v1/inference/"+job.AttemptID || u.RawQuery != "" || u.User != nil {
		return errors.New("invalid claim inference URL")
	}
	return nil
}

type client struct {
	base, token string
	http        *http.Client
}

func (c client) post(ctx context.Context, path string, body any, output any) (int, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		limited, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return resp.StatusCode, fmt.Errorf("API %d: %s", resp.StatusCode, strings.TrimSpace(string(limited)))
	}
	if output != nil && resp.StatusCode != 204 {
		if err := json.NewDecoder(resp.Body).Decode(output); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}
func run(ctx context.Context) error {
	if os.Getenv("AP_EXECUTION_PROFILE") != "disposable-fixture" {
		return errors.New("approved execution profile unavailable; only disposable-fixture is supported")
	}
	base := os.Getenv("AP_CONTROL_PLANE_URL")
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "http" || (parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "localhost") {
		return errors.New("disposable fixture requires loopback control-plane URL")
	}
	workerID := os.Getenv("AP_WORKER_ID")
	var token string
	if workerID == "" {
		return errors.New("AP_WORKER_ID required")
	}
	credentialFile := os.Getenv("AP_WORKER_CREDENTIAL_FILE")
	if credentialFile != "" {
		if info, statErr := os.Stat(credentialFile); statErr == nil {
			if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
				return errors.New("worker credential file must be regular and private")
			}
			data, readErr := os.ReadFile(credentialFile)
			if readErr != nil {
				return readErr
			}
			token = strings.TrimSpace(string(data))
		} else if !os.IsNotExist(statErr) {
			return statErr
		}
	}
	if token == "" && os.Getenv("AP_WORKER_ENROLLMENT_TOKEN") != "" {
		if credentialFile == "" {
			return errors.New("AP_WORKER_CREDENTIAL_FILE required for enrollment")
		}
		bootstrap := client{base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 15 * time.Second}}
		var enrolled struct {
			WorkerToken string `json:"workerToken"`
		}
		_, err = bootstrap.post(ctx, "/v1/workers/enroll", map[string]any{"id": workerID, "enrollmentToken": os.Getenv("AP_WORKER_ENROLLMENT_TOKEN"), "capabilities": map[string]string{"runtime": "opencode", "environment": "nix-flake", "profile": "disposable-fixture"}}, &enrolled)
		if err != nil {
			return err
		}
		if len(enrolled.WorkerToken) != 64 {
			return errors.New("invalid enrollment response")
		}
		if err = saveWorkerToken(credentialFile, enrolled.WorkerToken); err != nil {
			return err
		}
		token = enrolled.WorkerToken
	}
	if token == "" {
		return errors.New("worker credential unavailable")
	}
	c := client{base: strings.TrimRight(base, "/"), token: token, http: &http.Client{Timeout: 15 * time.Second}}
	var job claim
	status, err := c.post(ctx, "/v1/workers/"+url.PathEscape(workerID)+"/claim", map[string]any{}, &job)
	if err != nil {
		return err
	}
	if status == 204 {
		return nil
	}
	return executeClaim(ctx, c, job)
}

func saveWorkerToken(path, token string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".worker-token-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err = file.WriteString(token + "\n"); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func executeClaim(ctx context.Context, c client, job claim) error {
	if err := validateClaim(job); err != nil {
		if job.AttemptID != "" && job.FencingToken > 0 {
			completeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, _ = c.post(completeCtx, "/v1/attempts/"+url.PathEscape(job.AttemptID)+"/complete", map[string]any{"fencingToken": job.FencingToken, "exitStatus": 1, "result": map[string]string{"error": "invalid_claim"}}, nil)
		}
		return err
	}
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				heartbeatCtx, stop := context.WithTimeout(runCtx, 15*time.Second)
				_, err := c.post(heartbeatCtx, "/v1/attempts/"+url.PathEscape(job.AttemptID)+"/heartbeat", map[string]any{"fencingToken": job.FencingToken}, nil)
				stop()
				if err != nil {
					cancelRun()
					return
				}
			}
		}
	}()
	repo, err := url.Parse(job.RepositoryURL)
	if err == nil && repo.Scheme != "" && repo.Scheme != "file" && !(repo.Scheme == "http" && (repo.Hostname() == "127.0.0.1" || repo.Hostname() == "localhost")) {
		err = errors.New("disposable fixture requires local or loopback repository")
	}
	if err == nil && job.Definition.Scope == "" {
		err = errors.New("claimed task lacks scope prompt")
	}
	var root string
	if err == nil {
		root, err = os.MkdirTemp("", "agent-platform-work-")
	}
	if root != "" {
		defer os.RemoveAll(root)
	}
	var work string
	if err == nil {
		cloneURL := job.RepositoryURL
		if job.GitURL != "" {
			cloneURL = job.GitURL
		}
		work, err = workspace.Checkout(runCtx, cloneURL, job.BaselineCommit, root, job.GitToken, c.token)
	}
	var result any
	exit := 1
	if err == nil {
		adapter, adapterErr := opencode.New(work, filepath.Join(root, "agent-home"), nil)
		if adapterErr != nil {
			err = adapterErr
		} else {
			var captured opencode.Result
			captured, err = adapter.ExecuteClaim(runCtx, job.BaselineCommit, job.ProviderID, job.Model, job.InferenceURL, job.InferenceToken, job.Definition.Scope)
			if err == nil {
				err = publishFixtureChange(runCtx, work, job, c.token, &captured)
			}
			result = captured
			exit = captured.ExitStatus
		}
	}
	cancelRun()
	if err != nil {
		result = map[string]any{"error": err.Error(), "baselineCommit": job.BaselineCommit, "captured": result}
		if exit == 0 {
			exit = 1
		}
	}
	completeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, postErr := c.post(completeCtx, "/v1/attempts/"+url.PathEscape(job.AttemptID)+"/complete", map[string]any{"fencingToken": job.FencingToken, "exitStatus": exit, "result": result}, nil)
	if postErr != nil {
		return postErr
	}
	return err
}

func publishFixtureChange(ctx context.Context, work string, job claim, workerToken string, result *opencode.Result) error {
	if len(result.ChangedFiles) != 1 || result.ChangedFiles[0] != "agent-result.txt" {
		return errors.New("disposable fixture requires only agent-result.txt to change")
	}
	if len(job.JobID) != 32 {
		return errors.New("invalid fixture job ID")
	}
	commands := [][]string{{"add", "--", "agent-result.txt"}, {"-c", "user.name=" + job.GitCommitName, "-c", "user.email=" + job.GitCommitEmail, "commit", "-m", "Agent produced fixture result"}, {"rev-parse", "HEAD"}}
	pushURL := job.GitURL
	if pushURL != "" {
		u, err := url.Parse(pushURL)
		if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || !claimHex.MatchString(job.GitToken) {
			return errors.New("disposable fixture requires loopback push URL")
		}
		commands = append(commands, []string{"push", pushURL, "HEAD:refs/heads/ap-" + job.JobID})
	} else {
		repository, err := url.Parse(job.RepositoryURL)
		if err != nil || (repository.Scheme != "" && repository.Scheme != "file") {
			return errors.New("disposable fixture requires local or loopback repository")
		}
		commands = append(commands, []string{"push", job.RepositoryURL, "HEAD:refs/heads/ap-" + job.JobID})
	}
	for i, args := range commands {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", work}, args...)...)
		if i == 1 {
			cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME="+job.GitCommitName, "GIT_AUTHOR_EMAIL="+job.GitCommitEmail, "GIT_COMMITTER_NAME="+job.GitCommitName, "GIT_COMMITTER_EMAIL="+job.GitCommitEmail)
		}
		if i == 3 {
			cmd.Env = workspace.GitGrantEnv(job.GitToken, workerToken)
		}
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("fixture Git step %d: %w: %s", i, err, strings.TrimSpace(string(output)))
		}
		if i == 2 {
			result.HeadCommit = strings.TrimSpace(string(output))
		}
	}
	return nil
}
