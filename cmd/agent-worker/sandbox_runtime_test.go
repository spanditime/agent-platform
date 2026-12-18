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
	execCalls int
}

func newScriptedRuntime() *scriptedRuntime {
	return &scriptedRuntime{Fake: isolation.NewFake()}
}

func (r *scriptedRuntime) Exec(ctx context.Context, handle isolation.Handle, args ...string) (isolation.ExecResult, error) {
	return r.ExecWithOptions(ctx, handle, isolation.ExecOptions{}, args...)
}

func (r *scriptedRuntime) ExecWithOptions(ctx context.Context, handle isolation.Handle, options isolation.ExecOptions, args ...string) (isolation.ExecResult, error) {
	r.mu.Lock()
	r.execCalls++
	wait := r.execWait
	execErr := r.execErr
	r.mu.Unlock()
	if wait {
		<-ctx.Done()
		return isolation.ExecResult{ExitCode: -1}, ctx.Err()
	}
	if execErr != nil {
		return isolation.ExecResult{ExitCode: -1}, execErr
	}
	command := args
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--command" {
			command = args[i+1:]
			break
		}
	}
	if len(command) >= 2 && command[0] == "opencode" {
		switch {
		case command[1] == "--version":
			return isolation.ExecResult{Stdout: "opencode v2.4.1\n"}, nil
		case len(command) >= 3 && command[1] == "run" && command[2] == "--help":
			return isolation.ExecResult{Stdout: "--format --standalone --model --agent\n"}, nil
		case command[1] == "run":
			path := filepath.Join(options.Workdir, "agent-result.txt")
			if err := os.WriteFile(path, []byte("agent-produced\n"), 0600); err != nil {
				return isolation.ExecResult{ExitCode: 1, Stderr: err.Error()}, nil
			}
			return isolation.ExecResult{Stdout: "done\n"}, nil
		}
	}
	if len(command) > 0 && command[0] == "/bin/sh" {
		return isolation.ExecResult{ExitCode: 0}, nil
	}
	return isolation.ExecResult{Stdout: strings.Join(args, " ")}, nil
}

func testManagedRepo(t *testing.T, includeManifest bool) (string, string) {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "flake.lock"), []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if includeManifest {
		manifest := `apiVersion: platform/v1alpha1
kind: Project
metadata: {id: fixture, name: Fixture, description: Fixture}
repository: {stableBranch: main}
knowledge: {specificationProvider: openspec, specs: openspec/specs, changes: openspec/changes, tasks: planning/tasks, roadmap: docs/product/roadmap.yaml, architecture: docs/architecture, lessons: docs/governance/lessons}
developmentEnvironment: {provider: nix-flake, flake: ".", shell: default}
validation: {fast: [task, "validate:fast"], full: [task, "validate:full"], integration: [task, "validate:integration"], architecture: [task, "validate:architecture"], specs: [task, "validate:specs"]}
execution:
  profile: docker-sandbox
  supportedProfiles: [docker-sandbox]
  maxParallelAgents: 1
  sandbox:
    backend: docker-sandboxes
    image: example.invalid/opencode:latest
    writableAllowlist: [workspace, agent-home, tmp]
    egressAllowlist: [control-plane-inference, git-broker]
    resourceLimits: {cpu: "2", memory: 4Gi, timeout: 30m}
`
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

func TestExecuteClaimLaunchesRunsAndCleansUpSandbox(t *testing.T) {
	repo, baseline := testManagedRepo(t, true)
	job := testClaim(repo, baseline)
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
	raw, _ := json.Marshal(body["result"])
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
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
	runtime.execWait = true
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
