package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type workerState struct {
	ID              string `json:"id"`
	Token           string `json:"token"`
	ControlPlaneURL string `json:"controlPlaneUrl"`
}

type claimResponse struct {
	JobID          string          `json:"jobId"`
	AttemptID      string          `json:"attemptId"`
	FencingToken   int64           `json:"fencingToken"`
	BaselineCommit string          `json:"baselineCommit"`
	RepositoryURL  string          `json:"repositoryUrl"`
	GitURL         string          `json:"gitURL"`
	GitToken       string          `json:"gitToken"`
	GitCommitName  string          `json:"gitCommitName"`
	GitCommitEmail string          `json:"gitCommitEmail"`
	Model          string          `json:"model"`
	ProviderID     string          `json:"providerId"`
	RoleID         string          `json:"roleId"`
	AllowedPaths   []string        `json:"allowedPaths"`
	ProtectedPaths []string        `json:"protectedPaths"`
	SecretRefs     []string        `json:"secretRefs"`
	Definition     json.RawMessage `json:"definition"`
}

type probeJobResult struct {
	JobID             string   `json:"jobId"`
	AttemptID         string   `json:"attemptId"`
	HeadCommit        string   `json:"headCommit"`
	ChangedFiles      []string `json:"changedFiles"`
	SecretRedeemed    bool     `json:"secretRedeemed,omitempty"`
	SecretHash        string   `json:"secretHash,omitempty"`
	GrantReplayDenied bool     `json:"grantReplayDenied,omitempty"`
}

func runWorkerDaemon() error {
	base := controlPlaneURL()
	workerFile := filepath.Join(stateDir(), "worker.json")
	var state workerState
	if err := waitUntil(120*time.Second, 200*time.Millisecond, func() (bool, error) {
		data, err := os.ReadFile(workerFile)
		if err != nil {
			return false, nil
		}
		if json.Unmarshal(data, &state) != nil || state.ID == "" || state.Token == "" {
			return false, nil
		}
		return true, nil
	}); err != nil {
		return fmt.Errorf("waiting for worker credentials: %w", err)
	}
	if state.ControlPlaneURL != "" {
		base = strings.TrimRight(state.ControlPlaneURL, "/")
	}
	client := newTokenClient(base, state.Token)
	status, body, err := client.do(http.MethodPost, "/v1/workers/"+state.ID+"/register", map[string]any{
		"capabilities": map[string]string{"runtime": "opencode", "profile": "disposable-fixture", "environment": "nix-flake"},
	}, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("probe worker register: %d %v %.300s", status, err, body)
	}
	if err := waitUntil(120*time.Second, 200*time.Millisecond, func() (bool, error) {
		status, body, err := client.do(http.MethodGet, "/v1/workers/"+state.ID+"/state", nil, nil)
		if err != nil || status != http.StatusOK {
			return false, fmt.Errorf("worker state: %d %v %.200s", status, err, body)
		}
		value, err := decodeMap(body)
		if err != nil {
			return false, err
		}
		if value["state"] == "revoked" {
			return false, fmt.Errorf("worker revoked")
		}
		return value["state"] == "active", nil
	}); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "probe worker %s active\n", state.ID)
	for {
		status, body, err := client.do(http.MethodPost, "/v1/workers/"+state.ID+"/claim", map[string]any{}, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "probe worker claim error: %v\n", err)
			time.Sleep(time.Second)
			continue
		}
		if status == http.StatusNoContent {
			time.Sleep(250 * time.Millisecond)
			continue
		}
		if status == http.StatusConflict {
			time.Sleep(500 * time.Millisecond)
			continue
		}
		if status != http.StatusOK {
			fmt.Fprintf(os.Stderr, "probe worker claim status %d: %.300s\n", status, body)
			time.Sleep(time.Second)
			continue
		}
		var job claimResponse
		if err := json.Unmarshal(body, &job); err != nil {
			fmt.Fprintf(os.Stderr, "probe worker claim decode: %v\n", err)
			continue
		}
		if err := processProbeJob(client, state, job); err != nil {
			fmt.Fprintf(os.Stderr, "probe job %s failed: %v\n", job.JobID, err)
			result := map[string]any{"changedFiles": []string{}, "error": err.Error()}
			resultJSON, _ := json.Marshal(result)
			_, _, _ = client.do(http.MethodPost, "/v1/attempts/"+job.AttemptID+"/complete", map[string]any{
				"fencingToken": job.FencingToken, "exitStatus": 1, "result": json.RawMessage(resultJSON),
			}, nil)
			_ = writeStateJSON("results/"+job.JobID+".error", map[string]string{"error": err.Error()})
		}
	}
}

func processProbeJob(client *apiClient, state workerState, job claimResponse) error {
	status, body, err := client.do(http.MethodPost, "/v1/attempts/"+job.AttemptID+"/heartbeat", map[string]any{"fencingToken": job.FencingToken}, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("heartbeat: %d %v %.200s", status, err, body)
	}
	result := probeJobResult{JobID: job.JobID, AttemptID: job.AttemptID, ChangedFiles: []string{}}
	if contains(job.SecretRefs, "compose-secret") {
		grantStatus, grantBody, err := client.do(http.MethodPost, "/v1/attempts/"+job.AttemptID+"/secret-grants", map[string]any{
			"fencingToken": job.FencingToken, "name": "compose-secret", "purpose": "agent-runtime",
		}, nil)
		if err != nil || grantStatus != http.StatusCreated {
			return fmt.Errorf("secret grant: %d %v %.200s", grantStatus, err, grantBody)
		}
		grant, err := decodeMap(grantBody)
		if err != nil {
			return err
		}
		grantID, _ := grant["grantId"].(string)
		grantToken, _ := grant["grantToken"].(string)
		redeemClient := newTokenClient(client.base, grantToken)
		redeemStatus, redeemBody, err := redeemClient.do(http.MethodPost, "/v1/secret-grants/"+grantID+"/redeem", nil, nil)
		if err != nil || redeemStatus != http.StatusOK {
			return fmt.Errorf("secret redeem: %d %v %.200s", redeemStatus, err, redeemBody)
		}
		redeemed, err := decodeMap(redeemBody)
		if err != nil {
			return err
		}
		value, _ := redeemed["value"].(string)
		if value == "" {
			return fmt.Errorf("secret redeem returned empty value")
		}
		result.SecretRedeemed = true
		result.SecretHash = sha256Hex(value)
		replayStatus, _, _ := redeemClient.do(http.MethodPost, "/v1/secret-grants/"+grantID+"/redeem", nil, nil)
		result.GrantReplayDenied = replayStatus == http.StatusConflict
	}
	root, err := os.MkdirTemp("", "compose-probe-worker.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	head, changed, err := probeGitWork(job, root, state.Token)
	if err != nil {
		return err
	}
	result.HeadCommit = head
	result.ChangedFiles = changed
	if err := writeStateJSON("results/"+job.JobID+".json", result); err != nil {
		return err
	}
	resultMap := map[string]any{
		"changedFiles": changed,
		"headCommit":   head,
	}
	if result.SecretRedeemed {
		resultMap["secretRedeemed"] = true
		resultMap["secretHash"] = result.SecretHash
		resultMap["grantReplayDenied"] = result.GrantReplayDenied
	}
	resultJSON, _ := json.Marshal(resultMap)
	completeStatus, completeBody, err := client.do(http.MethodPost, "/v1/attempts/"+job.AttemptID+"/complete", map[string]any{
		"fencingToken": job.FencingToken, "exitStatus": 0, "result": json.RawMessage(resultJSON),
	}, nil)
	if err != nil || completeStatus != http.StatusOK {
		return fmt.Errorf("complete: %d %v %.300s", completeStatus, err, completeBody)
	}
	_ = state
	return nil
}

func gitGrantEnv(gitGrant, workerToken string) []string {
	env := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GIT_CONFIG_") || strings.HasPrefix(entry, "GIT_ASKPASS=") || strings.HasPrefix(entry, "GIT_TERMINAL_PROMPT=") {
			continue
		}
		env = append(env, entry)
	}
	return append(env,
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=http.extraHeader",
		"GIT_CONFIG_VALUE_0=Authorization: Bearer "+gitGrant,
		"GIT_CONFIG_KEY_1=http.extraHeader",
		"GIT_CONFIG_VALUE_1=X-Agent-Worker: "+workerToken,
		"GIT_TERMINAL_PROMPT=0")
}

func runGit(dir, gitGrant, workerToken string, args ...string) (string, error) {
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	command := exec.Command("git", args...)
	command.Env = gitGrantEnv(gitGrant, workerToken)
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}

func probeGitWork(job claimResponse, root, workerToken string) (string, []string, error) {
	cloneURL := job.GitURL
	if cloneURL == "" {
		cloneURL = job.RepositoryURL
	}
	dir := filepath.Join(root, "repo")
	if _, err := runGit("", job.GitToken, workerToken, "clone", "--no-checkout", "--", cloneURL, dir); err != nil {
		return "", nil, err
	}
	if _, err := runGit(dir, job.GitToken, workerToken, "checkout", "--detach", job.BaselineCommit); err != nil {
		return "", nil, err
	}
	changed := []string{}
	resultContent := fmt.Sprintf("job=%s\nprobe=deterministic\n", job.JobID)
	if err := os.WriteFile(filepath.Join(dir, "probe-result.txt"), []byte(resultContent), 0644); err != nil {
		return "", nil, err
	}
	changed = append(changed, "probe-result.txt")
	var definition struct {
		ChangeID    string `json:"changeId"`
		QueueTaskID string `json:"queueTaskId"`
	}
	if len(job.Definition) > 0 {
		_ = json.Unmarshal(job.Definition, &definition)
	}
	if definition.ChangeID != "" && definition.QueueTaskID != "" {
		tasksRel := filepath.ToSlash(filepath.Join("openspec", "changes", definition.ChangeID, "tasks.md"))
		tasksPath := filepath.Join(dir, filepath.FromSlash(tasksRel))
		if data, err := os.ReadFile(tasksPath); err == nil {
			needle := "- [ ] " + definition.QueueTaskID
			if strings.Contains(string(data), needle) {
				updated := strings.Replace(string(data), needle, "- [x] "+definition.QueueTaskID, 1)
				if err := os.WriteFile(tasksPath, []byte(updated), 0644); err != nil {
					return "", nil, err
				}
				changed = append(changed, tasksRel)
			}
		}
	}
	if _, err := runGit(dir, job.GitToken, workerToken, "add", "-A"); err != nil {
		return "", nil, err
	}
	commitName := job.GitCommitName
	if commitName == "" {
		commitName = "Agent Platform Probe"
	}
	commitEmail := job.GitCommitEmail
	if commitEmail == "" {
		commitEmail = "probe@example.invalid"
	}
	if _, err := runGit(dir, job.GitToken, workerToken, "-c", "user.name="+commitName, "-c", "user.email="+commitEmail, "commit", "-qm", "Probe result for "+job.JobID); err != nil {
		return "", nil, err
	}
	head, err := runGit(dir, job.GitToken, workerToken, "rev-parse", "HEAD")
	if err != nil {
		return "", nil, err
	}
	pushURL := job.GitURL
	if pushURL == "" {
		pushURL = job.RepositoryURL
	}
	if _, err := runGit(dir, job.GitToken, workerToken, "push", "-q", pushURL, "HEAD:refs/heads/ap-"+job.JobID); err != nil {
		return "", nil, err
	}
	return head, changed, nil
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
