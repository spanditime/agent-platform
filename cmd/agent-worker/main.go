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
	Definition     struct {
		Scope string `json:"scope"`
	} `json:"definition"`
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
	workerID, token, model := os.Getenv("AP_WORKER_ID"), os.Getenv("AP_WORKER_TOKEN"), os.Getenv("AP_WORKER_MODEL")
	if workerID == "" || token == "" || model == "" {
		return errors.New("AP_WORKER_ID, AP_WORKER_TOKEN and AP_WORKER_MODEL required")
	}
	c := client{base: strings.TrimRight(base, "/"), token: token, http: &http.Client{Timeout: 15 * time.Second}}
	if _, err = c.post(ctx, "/v1/workers/register", map[string]any{"id": workerID, "capabilities": map[string]any{"runtime": "opencode", "environment": "nix-flake", "profile": "disposable-fixture"}}, nil); err != nil {
		return err
	}
	var job claim
	status, err := c.post(ctx, "/v1/workers/"+url.PathEscape(workerID)+"/claim", map[string]any{}, &job)
	if err != nil {
		return err
	}
	if status == 204 {
		return nil
	}
	return executeClaim(ctx, c, job, model)
}

func executeClaim(ctx context.Context, c client, job claim, model string) error {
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
		work, err = workspace.Checkout(runCtx, job.RepositoryURL, job.BaselineCommit, root)
	}
	var result any
	exit := 1
	if err == nil {
		auth := map[string]string{}
		if key := os.Getenv("AP_AGENT_LOCAL_API_KEY"); key != "" {
			auth["LOCAL_API_KEY"] = key
		}
		adapter, adapterErr := opencode.New(work, filepath.Join(root, "agent-home"), auth)
		if adapterErr != nil {
			err = adapterErr
		} else {
			var captured opencode.Result
			captured, err = adapter.Execute(runCtx, job.BaselineCommit, model, job.Definition.Scope)
			if err == nil {
				err = publishFixtureChange(runCtx, work, job.JobID, &captured)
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

func publishFixtureChange(ctx context.Context, work, jobID string, result *opencode.Result) error {
	if len(result.ChangedFiles) != 1 || result.ChangedFiles[0] != "agent-result.txt" {
		return errors.New("disposable fixture requires only agent-result.txt to change")
	}
	pushURL := os.Getenv("AP_WORKER_PUSH_URL")
	u, err := url.Parse(pushURL)
	if err != nil || u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		return errors.New("disposable fixture requires loopback push URL")
	}
	if len(jobID) != 32 {
		return errors.New("invalid fixture job ID")
	}
	commands := [][]string{{"add", "--", "agent-result.txt"}, {"-c", "user.name=Agent Platform Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "Agent produced fixture result"}, {"rev-parse", "HEAD"}, {"push", pushURL, "HEAD:refs/heads/ap-" + jobID}}
	for i, args := range commands {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", work}, args...)...)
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
