package agentpolicy

import (
	"os"
	"path/filepath"
	"testing"
)

const testRoleYAML = `apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: developer
status: enforced-contract
capabilities:
  requiredModel: [coding, tool-use, structured-output]
writeScopes:
  allowed: ["cmd/**", "openspec/changes/**"]
  protected: ["openspec/specs/**", "docs/product/roadmap.yaml", "docs/governance/policy.yaml"]
`

func testPolicyYAML(profile string) string {
	return `version: 1
runtime:
  kind: opencode
  version: 2.4.1
  isolationProfile: ` + profile + `
workloadRoles:
  development: developer
protectedPaths: ["openspec/specs/**", "docs/product/roadmap.yaml", "docs/governance/policy.yaml"]
agents:
  developer:
    requiredModel: [coding, tool-use, structured-output]
    allowedPaths: ["cmd/**", "openspec/changes/**"]
    protectedPaths: ["openspec/specs/**", "docs/product/roadmap.yaml", "docs/governance/policy.yaml"]
    readOnly: false
    tools: [read, edit, write, bash, glob, grep]
    secretRefs: []
    policies:
      work: repository-work-v1
      sandbox: execution-isolation-v1
`
}

func TestParseRoleValidation(t *testing.T) {
	role, err := ParseRole("developer", []byte(testRoleYAML))
	if err != nil || role.ID != "developer" || len(role.AllowedPaths) != 2 {
		t.Fatalf("valid role rejected: %+v %v", role, err)
	}
	cases := map[string]string{
		"unknown capability": `apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: developer
capabilities: {requiredModel: [telepathy]}
writeScopes: {allowed: ["cmd/**"], protected: ["openspec/specs/**"]}
`,
		"missing scope": `apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: developer
capabilities: {requiredModel: [coding]}
writeScopes: {protected: ["openspec/specs/**"]}
`,
		"traversal path": `apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: developer
capabilities: {requiredModel: [coding]}
writeScopes: {allowed: ["../secrets/**"], protected: ["openspec/specs/**"]}
`,
		"absolute path": `apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: developer
capabilities: {requiredModel: [coding]}
writeScopes: {allowed: ["/etc"], protected: ["openspec/specs/**"]}
`,
	}
	for name, document := range cases {
		if _, err := ParseRole("developer", []byte(document)); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

func TestParsePolicyValidation(t *testing.T) {
	roles := map[string]Role{"developer": {ID: "developer", RequiredCapabilities: []string{"coding", "structured-output", "tool-use"}, AllowedPaths: []string{"cmd/**"}, ProtectedPaths: []string{"openspec/specs/**"}}}
	if _, err := ParsePolicy([]byte(testPolicyYAML("disposable-fixture")), roles); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	if _, err := ParsePolicy([]byte(testPolicyYAML("unconfined")), roles); ErrorCode(err) != "unsupported_runtime_profile" {
		t.Fatalf("unsupported profile error = %v", err)
	}
	unknownRole := []byte(`version: 1
runtime: {kind: opencode, version: 2.4.1, isolationProfile: disposable-fixture}
protectedPaths: ["openspec/specs/**"]
agents:
  missing-role:
    requiredModel: [coding]
    allowedPaths: ["cmd/**"]
    protectedPaths: ["openspec/specs/**"]
    readOnly: false
    tools: [read]
    secretRefs: []
    policies: {work: repository-work-v1, sandbox: execution-isolation-v1}
`)
	if _, err := ParsePolicy(unknownRole, roles); ErrorCode(err) != "unknown_role" {
		t.Fatalf("unknown role error = %v", err)
	}
	unknownCapability := []byte(`version: 1
runtime: {kind: opencode, version: 2.4.1, isolationProfile: disposable-fixture}
protectedPaths: ["openspec/specs/**"]
agents:
  developer:
    requiredModel: [telepathy]
    allowedPaths: ["cmd/**"]
    protectedPaths: ["openspec/specs/**"]
    readOnly: false
    tools: [read]
    secretRefs: []
    policies: {work: repository-work-v1, sandbox: execution-isolation-v1}
`)
	if _, err := ParsePolicy(unknownCapability, roles); ErrorCode(err) != "unknown_capability" {
		t.Fatalf("unknown capability error = %v", err)
	}
}

func TestRepositoryRoleAndPolicyDocumentsAreValid(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	entries, err := os.ReadDir(filepath.Join(root, ".agents", "roles"))
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]Role{}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".yaml" {
			continue
		}
		id := entry.Name()[:len(entry.Name())-5]
		raw, err := os.ReadFile(filepath.Join(root, ".agents", "roles", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		role, err := ParseRole(id, raw)
		if err != nil {
			t.Fatalf("role %s: %v", id, err)
		}
		roles[id] = role
	}
	policy, err := os.ReadFile(filepath.Join(root, ".agent-platform", "agents.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParsePolicy(policy, roles); err != nil {
		t.Fatalf("repository policy: %v", err)
	}
}

func TestEvaluateWorkspacePaths(t *testing.T) {
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "cmd"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workspace, "openspec", "specs"), 0755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(workspace, "cmd", "escape")); err != nil {
		t.Fatal(err)
	}
	allowed := []string{"cmd/**", "openspec/changes/**"}
	protected := []string{"openspec/specs/**", "docs/product/roadmap.yaml", "docs/governance/policy.yaml"}
	const baseline = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if violations := EvaluateWorkspacePaths(workspace, []string{"cmd/main.go"}, allowed, protected, nil, baseline); len(violations) != 0 {
		t.Fatalf("code-only path rejected: %v", violations)
	}
	for _, path := range []string{"openspec/specs/spec.md", "docs/product/roadmap.yaml", "docs/governance/policy.yaml"} {
		if violations := EvaluateWorkspacePaths(workspace, []string{path}, allowed, protected, nil, baseline); len(violations) == 0 || violations[0].Reason != "protected_path" {
			t.Fatalf("%s not protected: %v", path, violations)
		}
	}
	if violations := EvaluateWorkspacePaths(workspace, []string{"cmd/escape/secret"}, allowed, protected, nil, baseline); len(violations) == 0 || violations[0].Reason != "path_escape" {
		t.Fatalf("symlink escape not rejected: %v", violations)
	}
	auth := []ProtectedPathAuthorization{{Path: "docs/product/roadmap.yaml", BaseRevision: baseline, ChangeID: "approved-change"}}
	if violations := EvaluateWorkspacePaths(workspace, []string{"docs/product/roadmap.yaml"}, allowed, protected, auth, baseline); len(violations) != 0 {
		t.Fatalf("authorized protected path rejected: %v", violations)
	}
	if violations := EvaluateWorkspacePaths(workspace, []string{"docs/product/roadmap.yaml"}, allowed, protected, auth, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"); len(violations) == 0 {
		t.Fatal("authorization applied to a different revision")
	}
}
