package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spanditime/agent-platform/internal/domain/agentpolicy"
)

func TestValidateClaimGitAndRequiredFields(t *testing.T) {
	base := claim{
		JobID: "job", AttemptID: "attempt", FencingToken: 1,
		BaselineCommit: strings.Repeat("a", 40), RepositoryURL: "https://forgejo.example.invalid/fixture/repo",
		ProviderID: "chatgpt", Model: "gpt-test",
		InferenceURL: "http://127.0.0.1:8080/v1/inference/attempt", InferenceToken: strings.Repeat("a", 64),
		RoleID: "developer", RoleRevision: 1, CapabilityRevision: 1, ProjectPolicyRevision: 1,
		AllowedPaths: []string{"cmd/**"}, ProtectedPaths: []string{"openspec/specs/**"},
		Runtime: agentpolicy.Runtime{Kind: "opencode", Version: "2.4.1", IsolationProfile: "disposable-fixture"},
	}
	base.Definition.Scope = "Edit agent-result.txt"
	if err := validateClaim(base); err == nil {
		t.Fatal("remote repository claim without Git broker fields accepted")
	}
	base.GitURL = "http://127.0.0.1:8080/v1/git/attempt/fixture/repo.git"
	base.GitToken = strings.Repeat("b", 64)
	base.GitCommitName = "Worker"
	base.GitCommitEmail = "worker@example.invalid"
	if err := validateClaim(base); err != nil {
		t.Fatalf("valid Git claim rejected: %v", err)
	}
	for name, mutate := range map[string]func(*claim){
		"missing job id":      func(c *claim) { c.JobID = "" },
		"missing attempt id":  func(c *claim) { c.AttemptID = "" },
		"zero fencing token":  func(c *claim) { c.FencingToken = 0 },
		"missing baseline":    func(c *claim) { c.BaselineCommit = "" },
		"missing repository":  func(c *claim) { c.RepositoryURL = "" },
		"missing provider":    func(c *claim) { c.ProviderID = "" },
		"missing role":        func(c *claim) { c.RoleID = "" },
		"missing role rev":    func(c *claim) { c.RoleRevision = 0 },
		"missing cap rev":     func(c *claim) { c.CapabilityRevision = 0 },
		"missing policy rev":  func(c *claim) { c.ProjectPolicyRevision = 0 },
		"nil allowed paths":   func(c *claim) { c.AllowedPaths = nil },
		"nil protected paths": func(c *claim) { c.ProtectedPaths = nil },
		"bad runtime kind":    func(c *claim) { c.Runtime.Kind = "other" },
		"missing version":     func(c *claim) { c.Runtime.Version = "" },
		"bad inference query": func(c *claim) { c.InferenceURL += "?x=1" },
		"bad git scheme":      func(c *claim) { c.GitURL = "https://127.0.0.1:8080/v1/git/attempt/fixture/repo.git" },
		"bad git path":        func(c *claim) { c.GitURL = "http://127.0.0.1:8080/v1/git/other/fixture/repo.git" },
		"missing git token":   func(c *claim) { c.GitToken = "" },
		"missing git name":    func(c *claim) { c.GitCommitName = "" },
		"missing git email":   func(c *claim) { c.GitCommitEmail = "" },
	} {
		candidate := base
		mutate(&candidate)
		if err := validateClaim(candidate); err == nil {
			t.Fatalf("%s claim accepted", name)
		}
	}
}

func TestWorkerHelpersAndConfigEdges(t *testing.T) {
	for input, want := range map[string]string{
		"Unit Test 1": "unit-test-1",
		"---":         "step",
		"":            "step",
		"a.b/c":       "a-b-c",
	} {
		if got := testStepDirName(input); got != want {
			t.Fatalf("testStepDirName(%q) = %q, want %q", input, got, want)
		}
	}
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := readWorkerToken(filepath.Join(dir, "link")); err == nil {
		t.Fatal("symlink token file accepted")
	}
	if _, err := readWorkerToken(dir); err == nil {
		t.Fatal("directory token file accepted")
	}
	t.Setenv("AP_EXECUTION_PROFILE", "disposable-fixture")
	t.Setenv("AP_CONTROL_PLANE_URL", "http://localhost:8080/")
	t.Setenv("AP_WORKER_ID", testWorkerID)
	t.Setenv("AP_WORKER_TOKEN_FILE", "")
	t.Setenv("AP_WORKER_CREDENTIAL_FILE", "/tmp/credential-token")
	cfg, err := loadWorkerConfig()
	if err != nil || cfg.baseURL != "http://localhost:8080" || cfg.tokenFile != "/tmp/credential-token" {
		t.Fatalf("credential fallback config = %+v err=%v", cfg, err)
	}
	t.Setenv("AP_WORKER_CREDENTIAL_FILE", "")
	if _, err := loadWorkerConfig(); err == nil {
		t.Fatal("missing credential file accepted")
	}
	t.Setenv("AP_EXECUTION_PROFILE", "unconfined")
	if _, err := loadWorkerConfig(); err == nil {
		t.Fatal("unsupported execution profile accepted")
	}
}
