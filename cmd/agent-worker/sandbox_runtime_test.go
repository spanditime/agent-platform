package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spanditime/agent-platform/internal/domain/agentpolicy"
	"github.com/spanditime/agent-platform/internal/worker/isolation"
)

type scriptedRuntime struct {
	*isolation.Fake
	mu       sync.Mutex
	execErr  error
	execWait bool
	// waitOnAgent blocks inside an opencode run until the context is cancelled.
	waitOnAgent       bool
	execCalls         int
	agentCalls        int
	agentMode         string // "commit" (default), "dirty", "no-changes"
	preCommitMode     string // "pass" (default), "pass-when-fixed", "always-fail"
	commands          [][]string
	commandEnv        []map[string]string
	agentStarted      chan struct{}
	agentStartedOnce  sync.Once
}

func newScriptedRuntime() *scriptedRuntime {
	return &scriptedRuntime{Fake: isolation.NewFake(), agentStarted: make(chan struct{})}
}

func (r *scriptedRuntime) Exec(ctx context.Context, handle isolation.Handle, args ...string) (isolation.ExecResult, error) {
	return r.ExecWithOptions(ctx, handle, isolation.ExecOptions{}, args...)
}

func (r *scriptedRuntime) ExecWithOptions(ctx context.Context, handle isolation.Handle, options isolation.ExecOptions, args ...string) (isolation.ExecResult, error) {
	r.mu.Lock()
	r.execCalls++
	wait := r.execWait
	waitAgent := r.waitOnAgent
	execErr := r.execErr
	mode := r.agentMode
	preCommitMode := r.preCommitMode
	r.mu.Unlock()
	if wait {
		<-ctx.Done()
		return isolation.ExecResult{ExitCode: -1}, ctx.Err()
	}
	command := args
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--command" {
			command = args[i+1:]
			break
		}
	}
	r.mu.Lock()
	r.commands = append(r.commands, append([]string(nil), command...))
	r.commandEnv = append(r.commandEnv, options.Env)
	r.mu.Unlock()
	if len(command) >= 2 && command[0] == "opencode" {
		switch {
		case command[1] == "--version":
			return isolation.ExecResult{Stdout: "opencode v2.4.1\n"}, nil
		case len(command) >= 3 && command[1] == "run" && command[2] == "--help":
			return isolation.ExecResult{Stdout: "--format --standalone --model --agent\n"}, nil
		case command[1] == "run":
			r.mu.Lock()
			r.agentCalls++
			r.mu.Unlock()
			r.agentStartedOnce.Do(func() { close(r.agentStarted) })
			if waitAgent {
				<-ctx.Done()
				return isolation.ExecResult{ExitCode: 143, Stderr: "terminated"}, nil
			}
			prompt := ""
			if len(command) > 0 {
				prompt = command[len(command)-1]
			}
			fixRun := strings.Contains(prompt, "Pre-commit validation failed")
			content := "agent-produced\n"
			switch {
			case mode == "dirty":
				return writeUncommitted(options.Workdir, content), nil
			case mode == "no-changes":
				return isolation.ExecResult{Stdout: `{"type":"step_finish","sessionID":"ses_test_1"}` + "\n"}, nil
			case preCommitMode == "always-fail" && fixRun:
				content = "still-broken\n"
			case preCommitMode == "always-fail":
				content = "broken\n"
			case preCommitMode == "pass-when-fixed" && fixRun:
				content = "fixed\n"
			case preCommitMode == "pass-when-fixed":
				content = "broken\n"
			}
			if err := writeAndCommit(options.Workdir, "agent-result.txt", content); err != nil {
				return isolation.ExecResult{ExitCode: 1, Stderr: err.Error()}, nil
			}
			return isolation.ExecResult{Stdout: `{"type":"step_finish","sessionID":"ses_test_1"}` + "\n"}, nil
		}
	}
	if len(command) > 0 && command[0] == "pre-commit-check" {
		data, err := os.ReadFile(filepath.Join(options.Workdir, "agent-result.txt"))
		if err != nil {
			return isolation.ExecResult{ExitCode: 1, Stderr: err.Error()}, nil
		}
		content := string(data)
		switch preCommitMode {
		case "always-fail":
			return isolation.ExecResult{ExitCode: 1, Stderr: "pre-commit rejected broken change"}, nil
		case "pass-when-fixed":
			if content != "fixed\n" {
				return isolation.ExecResult{ExitCode: 1, Stderr: "pre-commit expects fixed content"}, nil
			}
		}
		return isolation.ExecResult{Stdout: "pre-commit passed", ExitCode: 0}, nil
	}
	if execErr != nil {
		return isolation.ExecResult{ExitCode: -1}, execErr
	}
	if len(command) > 0 && command[0] == "/bin/sh" {
		return isolation.ExecResult{ExitCode: 0}, nil
	}
	return isolation.ExecResult{Stdout: strings.Join(args, " ")}, nil
}

func writeUncommitted(workdir, content string) isolation.ExecResult {
	if err := os.WriteFile(filepath.Join(workdir, "agent-result.txt"), []byte(content), 0600); err != nil {
		return isolation.ExecResult{ExitCode: 1, Stderr: err.Error()}
	}
	return isolation.ExecResult{Stdout: `{"type":"step_finish","sessionID":"ses_test_1"}` + "\n"}
}

func writeAndCommit(workdir, name, content string) error {
	if err := os.WriteFile(filepath.Join(workdir, name), []byte(content), 0600); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"add", "--", name},
		{"-c", "user.name=Worker", "-c", "user.email=worker@example.invalid", "commit", "-qm", "agent change"},
	} {
		cmd := exec.Command("git", append([]string{"-C", workdir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return &scriptedGitError{args: args, err: err, out: string(out)}
		}
	}
	return nil
}

type scriptedGitError struct {
	args []string
	err  error
	out  string
}

func (e *scriptedGitError) Error() string {
	return "git " + strings.Join(e.args, " ") + ": " + e.err.Error() + ": " + strings.TrimSpace(e.out)
}

const testManifest = `apiVersion: platform/v1alpha1
kind: Project
metadata: {id: fixture, name: Fixture, description: Fixture}
repository: {stableBranch: main}
knowledge: {specificationProvider: openspec, specs: openspec/specs, changes: openspec/changes, tasks: planning/tasks, roadmap: docs/product/roadmap.yaml, architecture: docs/architecture, lessons: docs/governance/lessons}
developmentEnvironment: {provider: nix-flake, flake: ".", shell: default}
validation:
  fast: [task, "validate:fast"]
  full: [task, "validate:full"]
  integration: [task, "validate:integration"]
  architecture: [task, "validate:architecture"]
  specs: [task, "validate:specs"]
  preCommit:
    - [pre-commit-check, fixture]
execution:
  profile: docker-sandbox
  supportedProfiles: [docker-sandbox]
  maxParallelAgents: 1
  maxFixAttempts: 3
  sandbox:
    backend: docker-sandboxes
    image: example.invalid/opencode:latest
    writableAllowlist: [workspace, agent-home, tmp]
    egressAllowlist: [control-plane-inference, git-broker]
    resourceLimits: {cpu: "2", memory: 4Gi, timeout: 30m}
`

func testManagedRepo(t *testing.T, includeManifest bool) (string, string) {
	t.Helper()
	manifest := ""
	if includeManifest {
		manifest = testManifest
	}
	return testManagedRepoWithManifest(t, manifest)
}

func testManagedRepoWithManifest(t *testing.T, manifest string) (string, string) {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "flake.lock"), []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if manifest != "" {
		if err := os.WriteFile(filepath.Join(repo, "project.yaml"), []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
	}
	commands := [][]string{
		{"init", "-q"},
		{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "add", "."},
		{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "baseline"},
		{"rev-parse", "HEAD"},
	}
	var head string
	for _, args := range commands {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		head = strings.TrimSpace(string(out))
	}
	return repo, head
}

func testClaim(repo, baseline string) claim {
	job := claim{
		JobID: strings.Repeat("1", 32), AttemptID: "attempt-1", FencingToken: 1,
		BaselineCommit: baseline, RepositoryURL: repo,
		GitCommitName: "Worker", GitCommitEmail: "worker@example.invalid",
		ProviderID: "deepseek", Model: "deepseek-flash",
		InferenceURL: "http://127.0.0.1:8080/v1/inference/attempt-1", InferenceToken: strings.Repeat("a", 64),
		RoleID: "developer", RoleRevision: 1, CapabilityRevision: 1, ProjectPolicyRevision: 1,
		AllowedPaths: []string{"agent-result.txt"}, ProtectedPaths: []string{"openspec/specs/**"},
		ProtectedPathAuthorizations: []agentpolicy.ProtectedPathAuthorization{},
		Runtime: agentpolicy.Runtime{Kind: "opencode", Version: "2.4.1"},
	}
	job.Definition.Scope = "Create agent-result.txt"
	return job
}

func completionServer(t *testing.T) (*httptest.Server, *map[string]any) {
	t.Helper()
	var mu sync.Mutex
	completed := map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/complete") {
			if err := json.NewDecoder(r.Body).Decode(&completed); err != nil {
				t.Errorf("decode completion: %v", err)
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	return server, &completed
}

func completedResult(t *testing.T, completed map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(completed["result"])
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestExecuteClaimLaunchesRunsAndCleansUpSandbox(t *testing.T) {
	repo, baseline := testManagedRepo(t, true)
	job := testClaim(repo, baseline)
	job.GitToken = strings.Repeat("c", 64)
	job.Definition.TestSteps = []testStepDefinition{{Name: "check", Command: []string{"/bin/sh", "-c", "true"}}}
	server, completed := completionServer(t)
	defer server.Close()
	client := client{base: server.URL, token: strings.Repeat("b", 64), http: server.Client()}
	runtime := newScriptedRuntime()
	if err := executeClaimWithRuntime(context.Background(), client, job, runtime, "ap-12345678-"); err != nil {
		t.Fatalf("executeClaim: %v", err)
	}
	if runtime.execCalls == 0 {
		t.Fatal("agent was not executed inside sandbox")
	}
	if leftover := runtime.Leftover(); len(leftover) != 0 {
		t.Fatalf("leftover sandboxes: %v", leftover)
	}
	if len(runtime.Stopped()) == 0 {
		t.Fatal("sandbox stop was not called")
	}
	body := *completed
	if body["exitStatus"].(float64) != 0 {
		t.Fatalf("completion exitStatus = %v", body["exitStatus"])
	}
	result := completedResult(t, body)
	sandbox, ok := result["sandbox"].(map[string]any)
	if !ok {
		t.Fatalf("sandbox evidence missing: %v", result)
	}
	if sandbox["backend"] != "docker-sandboxes" || sandbox["verified"] != true || sandbox["profileRevision"] == "" {
		t.Fatalf("incomplete sandbox evidence: %v", sandbox)
	}
	checks, ok := sandbox["negativeChecks"].(map[string]any)
	if !ok || len(checks) == 0 || checks["writeOutsideWorkspaceBlocked"] != true {
		t.Fatalf("negative checks missing: %v", sandbox["negativeChecks"])
	}
	cleanup, ok := sandbox["cleanup"].(map[string]any)
	if !ok || cleanup["stopped"] != true || cleanup["leftover"] != false {
		t.Fatalf("cleanup evidence missing: %v", sandbox["cleanup"])
	}
	if result["sessionId"] != "ses_test_1" || result["sessionState"] != "completed" {
		t.Fatalf("session evidence missing: %v", result)
	}
	events, ok := result["sessionEvents"].([]any)
	if !ok || len(events) == 0 {
		t.Fatalf("session events missing: %v", result["sessionEvents"])
	}
	preCommit, ok := result["preCommit"].([]any)
	if !ok || len(preCommit) != 1 {
		t.Fatalf("pre-commit evidence missing: %v", result["preCommit"])
	}
	if result["published"] != true || result["branch"] != "ap-"+job.JobID {
		t.Fatalf("publication evidence missing: %v", result)
	}
	head, _ := result["headCommit"].(string)
	if len(head) != 40 {
		t.Fatalf("published head missing: %q", head)
	}
	branchHead, err := exec.Command("git", "-C", repo, "rev-parse", "refs/heads/ap-"+job.JobID).Output()
	if err != nil || strings.TrimSpace(string(branchHead)) != head {
		t.Fatalf("attempt branch head mismatch: %q err=%v", branchHead, err)
	}
	mainHead, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(mainHead)) != baseline {
		t.Fatalf("stable branch changed: %q err=%v", mainHead, err)
	}
	// The agent session environment must not receive worker/Git credentials.
	for _, env := range runtime.commandEnv {
		for key, value := range env {
			if strings.Contains(key, "GIT") || key == "AP_WORKER_TOKEN" || value == job.GitToken || value == client.token {
				t.Fatalf("agent environment leaked credential %s", key)
			}
		}
	}
}

func TestExecuteClaimFailsClosedWhenSandboxUnavailable(t *testing.T) {
	repo, baseline := testManagedRepo(t, true)
	job := testClaim(repo, baseline)
	server, completed := completionServer(t)
	defer server.Close()
	client := client{base: server.URL, token: strings.Repeat("b", 64), http: server.Client()}
	runtime := newScriptedRuntime()
	runtime.AvailableError = os.ErrNotExist
	if err := executeClaimWithRuntime(context.Background(), client, job, runtime, "ap-"); err == nil {
		t.Fatal("unavailable sandbox did not fail the attempt")
	}
	if runtime.execCalls != 0 {
		t.Fatal("agent executed despite unavailable sandbox")
	}
	raw, _ := json.Marshal((*completed)["result"])
	if !strings.Contains(string(raw), "isolation capability failure") || !strings.Contains(string(raw), `"verified":false`) {
		t.Fatalf("fail-closed evidence missing: %s", raw)
	}
}

func TestExecuteClaimFailsClosedWhenPreflightFails(t *testing.T) {
	repo, baseline := testManagedRepo(t, true)
	job := testClaim(repo, baseline)
	server, completed := completionServer(t)
	defer server.Close()
	client := client{base: server.URL, token: strings.Repeat("b", 64), http: server.Client()}
	runtime := newScriptedRuntime()
	runtime.ProbeResults = map[string]bool{"writeOutsideWorkspaceBlocked": false}
	if err := executeClaimWithRuntime(context.Background(), client, job, runtime, "ap-"); err == nil {
		t.Fatal("failed preflight did not stop the attempt")
	}
	if runtime.execCalls != 0 {
		t.Fatal("agent executed despite failed preflight")
	}
	if len(runtime.Leftover()) != 0 {
		t.Fatal("sandbox leaked after failed preflight")
	}
	raw, _ := json.Marshal((*completed)["result"])
	if !strings.Contains(string(raw), "isolation preflight failed") {
		t.Fatalf("preflight failure not recorded: %s", raw)
	}
}

func TestExecuteClaimStopsSandboxOnTimeout(t *testing.T) {
	repo, _ := testManagedRepo(t, true)
	// Replace the timeout with a short value for this test.
	manifestPath := filepath.Join(repo, "project.yaml")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest = []byte(strings.Replace(string(manifest), "timeout: 30m", "timeout: 50ms", 1))
	if err := os.WriteFile(manifestPath, manifest, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "-C", repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qam", "short timeout")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("commit timeout change: %v %s", err, out)
	}
	baselineOut, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	job := testClaim(repo, strings.TrimSpace(string(baselineOut)))
	server, completed := completionServer(t)
	defer server.Close()
	client := client{base: server.URL, token: strings.Repeat("b", 64), http: server.Client()}
	runtime := newScriptedRuntime()
	runtime.waitOnAgent = true
	start := time.Now()
	err = executeClaimWithRuntime(context.Background(), client, job, runtime, "ap-")
	if err == nil {
		t.Fatal("timed-out attempt returned success")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("sandbox timeout was not bounded")
	}
	if len(runtime.Stopped()) == 0 || len(runtime.Leftover()) != 0 {
		t.Fatal("sandbox was not stopped after timeout")
	}
	raw, _ := json.Marshal((*completed)["result"])
	if !strings.Contains(string(raw), "sandbox timeout") {
		t.Fatalf("timeout not recorded: %s", raw)
	}
	result := completedResult(t, *completed)
	if result["sessionState"] != "cancelled" || result["cancelled"] != true {
		t.Fatalf("timeout cancellation not recorded: %v", result)
	}
}

func TestExecuteClaimCancellationReportsCancelledSession(t *testing.T) {
	repo, baseline := testManagedRepo(t, true)
	job := testClaim(repo, baseline)
	server, completed := completionServer(t)
	defer server.Close()
	client := client{base: server.URL, token: strings.Repeat("b", 64), http: server.Client()}
	runtime := newScriptedRuntime()
	runtime.waitOnAgent = true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- executeClaimWithRuntime(ctx, client, job, runtime, "ap-") }()
	select {
	case <-runtime.agentStarted:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("agent session did not start")
	}
	cancel()
	var err error
	select {
	case err = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled attempt did not stop")
	}
	if err == nil {
		t.Fatal("cancelled attempt returned success")
	}
	result := completedResult(t, *completed)
	if (*completed)["exitStatus"].(float64) == 0 {
		t.Fatal("cancelled attempt reported exit 0")
	}
	if result["cancelled"] != true || result["sessionState"] != "cancelled" {
		t.Fatalf("cancelled session result = %v", result)
	}
	if len(runtime.Stopped()) == 0 || len(runtime.Leftover()) != 0 {
		t.Fatal("sandbox was not stopped after cancellation")
	}
}

func TestExecuteClaimDirtyTreeStopsAttempt(t *testing.T) {
	repo, baseline := testManagedRepo(t, true)
	job := testClaim(repo, baseline)
	server, completed := completionServer(t)
	defer server.Close()
	client := client{base: server.URL, token: strings.Repeat("b", 64), http: server.Client()}
	runtime := newScriptedRuntime()
	runtime.agentMode = "dirty"
	err := executeClaimWithRuntime(context.Background(), client, job, runtime, "ap-")
	if err == nil {
		t.Fatal("dirty tree did not stop the attempt")
	}
	result := completedResult(t, *completed)
	if !strings.Contains(result["error"].(string), "git tree is not clean") {
		t.Fatalf("dirty tree error missing: %v", result)
	}
	dirty, ok := result["dirtyFiles"].([]any)
	if !ok || len(dirty) != 1 || dirty[0] != "agent-result.txt" {
		t.Fatalf("dirty files not recorded: %v", result)
	}
	if result["published"] == true {
		t.Fatal("dirty tree was published")
	}
	if _, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "refs/heads/ap-"+job.JobID).Output(); err == nil {
		t.Fatal("dirty tree created an attempt branch")
	}
}

func TestExecuteClaimPreCommitFailureFixedByAgent(t *testing.T) {
	repo, baseline := testManagedRepo(t, true)
	job := testClaim(repo, baseline)
	server, completed := completionServer(t)
	defer server.Close()
	client := client{base: server.URL, token: strings.Repeat("b", 64), http: server.Client()}
	runtime := newScriptedRuntime()
	runtime.preCommitMode = "pass-when-fixed"
	if err := executeClaimWithRuntime(context.Background(), client, job, runtime, "ap-"); err != nil {
		t.Fatalf("fixed attempt failed: %v", err)
	}
	result := completedResult(t, *completed)
	if result["fixAttempts"].(float64) != 1 || result["sessionState"] != "completed" || result["published"] != true {
		t.Fatalf("fix loop result = %v", result)
	}
	if runtime.agentCalls != 2 {
		t.Fatalf("agent calls = %d, want 2", runtime.agentCalls)
	}
	resumed := false
	for _, command := range runtime.commands {
		for i := 0; i+1 < len(command); i++ {
			if command[i] == "--session" && command[i+1] == "ses_test_1" {
				resumed = true
			}
		}
	}
	if !resumed {
		t.Fatal("fix attempt did not resume the persisted session id")
	}
	branchHead, err := exec.Command("git", "-C", repo, "rev-parse", "refs/heads/ap-"+job.JobID).Output()
	if err != nil || strings.TrimSpace(string(branchHead)) != result["headCommit"].(string) {
		t.Fatalf("fixed revision was not published: %q %v", branchHead, err)
	}
	show, err := exec.Command("git", "-C", repo, "show", "refs/heads/ap-"+job.JobID+":agent-result.txt").Output()
	if err != nil || string(show) != "fixed\n" {
		t.Fatalf("published fixed content = %q err=%v", show, err)
	}
}

func TestExecuteClaimMissingPreCommitFailsClosed(t *testing.T) {
	manifest := strings.Replace(testManifest, "  preCommit:\n    - [pre-commit-check, fixture]\n", "", 1)
	repo, baseline := testManagedRepoWithManifest(t, manifest)
	job := testClaim(repo, baseline)
	server, completed := completionServer(t)
	defer server.Close()
	client := client{base: server.URL, token: strings.Repeat("b", 64), http: server.Client()}
	runtime := newScriptedRuntime()
	if err := executeClaimWithRuntime(context.Background(), client, job, runtime, "ap-"); err == nil {
		t.Fatal("missing pre-commit checks accepted")
	}
	if runtime.execCalls != 0 {
		t.Fatal("agent ran without declared pre-commit checks")
	}
	result := completedResult(t, *completed)
	if !strings.Contains(result["error"].(string), "validation.preCommit is required") {
		t.Fatalf("missing checks error = %v", result)
	}
	if result["published"] == true {
		t.Fatal("attempt without pre-commit checks was published")
	}
}

func TestExecuteClaimFixLimitRecordsPermanentFailure(t *testing.T) {
	manifest := strings.Replace(testManifest, "maxFixAttempts: 3", "maxFixAttempts: 1", 1)
	repo, baseline := testManagedRepoWithManifest(t, manifest)
	job := testClaim(repo, baseline)
	server, completed := completionServer(t)
	defer server.Close()
	client := client{base: server.URL, token: strings.Repeat("b", 64), http: server.Client()}
	runtime := newScriptedRuntime()
	runtime.preCommitMode = "always-fail"
	err := executeClaimWithRuntime(context.Background(), client, job, runtime, "ap-")
	if err == nil {
		t.Fatal("unfixed pre-commit failure succeeded")
	}
	result := completedResult(t, *completed)
	if result["permanentFailure"] != true || result["retryable"] != false || result["failureKind"] != "fix_limit_reached" {
		t.Fatalf("permanent failure record = %v", result)
	}
	if result["fixAttempts"].(float64) != 1 || result["published"] == true {
		t.Fatalf("fix limit result = %v", result)
	}
	if !strings.Contains(result["error"].(string), "fix-attempt limit 1 reached") {
		t.Fatalf("fix limit error = %v", result["error"])
	}
	if _, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "refs/heads/ap-"+job.JobID).Output(); err == nil {
		t.Fatal("failing attempt published an integration branch")
	}
}

func TestResolveSandboxEgressMapsLabels(t *testing.T) {
	job := testClaim("/tmp/repo", strings.Repeat("a", 40))
	job.InferenceURL = "http://127.0.0.1:8080/v1/inference/attempt-1"
	job.GitURL = "http://127.0.0.1:8080/v1/git/attempt-1/fixture/repo.git"
	got, err := resolveSandboxEgress([]string{"control-plane-inference", "git-broker", "approved-providers", "api.example.com:443"}, job)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"127.0.0.1:8080", "api.example.com:443"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("egress = %v, want %v", got, want)
	}
	if _, err := resolveSandboxEgress([]string{"unknown-label"}, job); err == nil {
		t.Fatal("unknown symbolic egress label accepted")
	}
}
