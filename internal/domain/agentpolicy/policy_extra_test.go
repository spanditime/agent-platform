package agentpolicy

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCapabilityHelpersRejectUnknownAndEmpty(t *testing.T) {
	got, err := NormalizeCapabilities([]string{"coding", "coding", "review"})
	if err != nil || !reflect.DeepEqual(got, []string{"coding", "review"}) {
		t.Fatalf("NormalizeCapabilities = %v, %v", got, err)
	}
	if got, err := NormalizeCapabilities(nil); err != nil || len(got) != 0 {
		t.Fatalf("empty capabilities = %v, %v", got, err)
	}
	if _, err := NormalizeCapabilities([]string{"unknown"}); ErrorCode(err) != "unknown_capability" {
		t.Fatalf("unknown capability error = %v", err)
	}
	if err := ValidateCapabilityList(nil, "model"); ErrorCode(err) != "missing_capability" {
		t.Fatalf("missing capability error = %v", err)
	}
	if err := ValidateCapabilityList([]string{"coding", "telepathy"}, "model"); ErrorCode(err) != "unknown_capability" {
		t.Fatalf("invalid capability error = %v", err)
	}
}

func TestNormalizeRepoPathRejectsUnsafePaths(t *testing.T) {
	for _, valid := range []struct {
		raw  string
		glob bool
		want string
	}{
		{"cmd/main.go", false, "cmd/main.go"},
		{"cmd/../docs/readme.md", false, "docs/readme.md"},
		{"cmd/**", true, "cmd/**"},
		{"cmd/*.go", true, "cmd/*.go"},
	} {
		got, err := NormalizeRepoPath(valid.raw, valid.glob)
		if err != nil || got != valid.want {
			t.Fatalf("NormalizeRepoPath(%q,%v) = %q,%v; want %q", valid.raw, valid.glob, got, err, valid.want)
		}
	}
	for _, invalid := range []string{"", "/absolute", `cmd\file`, "../escape", "a/../../escape", "cmd//file", "cmd/<bad>"} {
		if _, err := NormalizeRepoPath(invalid, false); err == nil {
			t.Fatalf("unsafe path %q accepted", invalid)
		}
	}
	if _, err := NormalizeRepoPath("cmd/*.go", false); err == nil {
		t.Fatal("glob accepted without allowGlob")
	}
	if _, err := NormalizeRepoPath(".", true); err == nil {
		t.Fatal("dot path accepted")
	}
}

func TestParseRoleEdgeCases(t *testing.T) {
	base := `apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: developer
readOnly: %s
capabilities: {requiredModel: [coding]}
writeScopes: {allowed: %s, protected: ["openspec/specs/**"]}
`
	if _, err := ParseRole("developer", []byte(fmt.Sprintf(base, "true", "[]"))); err != nil {
		t.Fatalf("valid read-only role rejected: %v", err)
	}
	cases := map[string]string{
		"readonly with allowed": fmt.Sprintf(base, "true", `["cmd/**"]`),
		"non-readonly empty":    fmt.Sprintf(base, "false", "[]"),
		"missing protected": `apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: developer
capabilities: {requiredModel: [coding]}
writeScopes: {allowed: ["cmd/**"]}
`,
		"wrong id": `apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: other
capabilities: {requiredModel: [coding]}
writeScopes: {allowed: ["cmd/**"], protected: ["openspec/specs/**"]}
`,
		"malformed yaml": "id: [",
	}
	for name, document := range cases {
		if _, err := ParseRole("developer", []byte(document)); err == nil {
			t.Fatalf("%s role accepted", name)
		}
	}
}

func TestParsePolicyRejectsInvalidFields(t *testing.T) {
	roles := map[string]Role{"developer": {ID: "developer", RequiredCapabilities: []string{"coding"}, AllowedPaths: []string{"cmd/**"}, ProtectedPaths: []string{"openspec/specs/**"}}}
	validAgent := `    tools: [read, write]
    secretRefs: []
    policies: {work: repository-work-v1, sandbox: execution-isolation-v1}
`
	doc := func(version, kind, runtimeVersion, profile, agents, workloads string) string {
		return "version: " + version + `
runtime: {kind: ` + kind + `, version: ` + runtimeVersion + `, isolationProfile: ` + profile + `}
workloadRoles: ` + workloads + `
agents:
` + agents
	}
	if _, err := ParsePolicy([]byte(doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n"+validAgent, "{development: developer}")), roles); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	cases := map[string]string{
		"bad yaml":             "version: [",
		"unknown top field":    "version: 1\nunknown: true\n",
		"bad version":          doc("2", "opencode", "2.4.1", "disposable-fixture", "  developer:\n"+validAgent, "{}"),
		"bad runtime kind":     doc("1", "other", "2.4.1", "disposable-fixture", "  developer:\n"+validAgent, "{}"),
		"bad runtime version":  doc("1", "opencode", "latest", "disposable-fixture", "  developer:\n"+validAgent, "{}"),
		"missing agents":       doc("1", "opencode", "2.4.1", "disposable-fixture", "  {}", "{}"),
		"missing role agents":  "version: 1\nruntime: {kind: opencode, version: 2.4.1, isolationProfile: disposable-fixture}\nagents: {}\n",
		"invalid role id":      doc("1", "opencode", "2.4.1", "disposable-fixture", "  Bad_Role:\n"+validAgent, "{}"),
		"missing tools":        doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n    secretRefs: []\n    policies: {work: repository-work-v1, sandbox: execution-isolation-v1}\n", "{}"),
		"invalid tool":         doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n    tools: [Read]\n    secretRefs: []\n    policies: {work: repository-work-v1, sandbox: execution-isolation-v1}\n", "{}"),
		"duplicate tool":       doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n    tools: [read, read]\n    secretRefs: []\n    policies: {work: repository-work-v1, sandbox: execution-isolation-v1}\n", "{}"),
		"missing secret refs":  doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n    tools: [read]\n    policies: {work: repository-work-v1, sandbox: execution-isolation-v1}\n", "{}"),
		"invalid secret ref":   doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n    tools: [read]\n    secretRefs: [Bad]\n    policies: {work: repository-work-v1, sandbox: execution-isolation-v1}\n", "{}"),
		"duplicate secret ref": doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n    tools: [read]\n    secretRefs: [token, token]\n    policies: {work: repository-work-v1, sandbox: execution-isolation-v1}\n", "{}"),
		"missing policies":     doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n    tools: [read]\n    secretRefs: []\n", "{}"),
		"unknown workload":     doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n"+validAgent, "{deploy: developer}"),
		"unconfigured mapping": doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n"+validAgent, "{planning: reviewer}"),
	}
	for name, raw := range cases {
		if _, err := ParsePolicy([]byte(raw), roles); err == nil {
			t.Fatalf("%s policy accepted", name)
		}
	}
	missingConfiguredRole := map[string]Role{
		"developer": {ID: "developer", RequiredCapabilities: []string{"coding"}, AllowedPaths: []string{"cmd/**"}, ProtectedPaths: []string{"openspec/specs/**"}},
		"reviewer":  {ID: "reviewer", RequiredCapabilities: []string{"review"}, AllowedPaths: []string{"cmd/**"}, ProtectedPaths: []string{"openspec/specs/**"}},
	}
	if _, err := ParsePolicy([]byte(doc("1", "opencode", "2.4.1", "disposable-fixture", "  developer:\n"+validAgent, "{}")), missingConfiguredRole); ErrorCode(err) != "invalid_agent_policy" {
		t.Fatalf("missing configured role error = %v", err)
	}
}

func TestAuthorizationAndPathEvaluationEdges(t *testing.T) {
	auth, err := NormalizeAuthorization(ProtectedPathAuthorization{Path: " docs/product/roadmap.yaml ", BaseRevision: " base ", ChangeID: " change "})
	if err != nil || auth.Path != "docs/product/roadmap.yaml" || auth.BaseRevision != "base" || auth.ChangeID != "change" {
		t.Fatalf("normalized auth = %+v err=%v", auth, err)
	}
	for _, invalid := range []ProtectedPathAuthorization{
		{Path: "docs/*", BaseRevision: "base", ChangeID: "change"},
		{Path: "../escape", BaseRevision: "base", ChangeID: "change"},
		{Path: "docs/file", BaseRevision: "", ChangeID: "change"},
		{Path: "docs/file", BaseRevision: "base", ChangeID: ""},
	} {
		if _, err := NormalizeAuthorization(invalid); err == nil {
			t.Fatalf("invalid authorization %+v accepted", invalid)
		}
	}
	if !MatchScope("cmd/**", "cmd") || !MatchScope("cmd/**", "cmd/main.go") || MatchScope("cmd/**", "cmd2/main.go") || !MatchScope("docs/*.md", "docs/readme.md") {
		t.Fatal("scope matching is wrong")
	}
	got := EvaluatePaths([]string{"cmd/a.go", "outside/x.go", "outside/x.go", "../escape", "openspec/specs/spec.md"},
		[]string{"cmd/**"}, []string{"openspec/specs/**"}, nil, "base")
	seen := map[string]bool{}
	for _, violation := range got {
		seen[violation.Path+"|"+violation.Reason] = true
	}
	for _, want := range []string{"outside/x.go|outside_allowed_scope", "../escape|path_escape", "openspec/specs/spec.md|protected_path"} {
		if !seen[want] {
			t.Fatalf("missing violation %q in %+v", want, got)
		}
	}
	if len(got) != 3 {
		t.Fatalf("unexpected violations (dedupe expected): %+v", got)
	}
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "cmd"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), filepath.Join(workspace, "cmd", "broken")); err != nil {
		t.Fatal(err)
	}
	if violations := EvaluateWorkspacePaths(workspace, []string{"cmd/broken"}, []string{"cmd/**"}, nil, nil, "base"); len(violations) == 0 || violations[0].Reason != "path_escape" {
		t.Fatalf("broken symlink not rejected: %+v", violations)
	}
	if violations := EvaluateWorkspacePaths(workspace, []string{"../escape"}, []string{"cmd/**"}, nil, nil, "base"); len(violations) == 0 || violations[0].Reason != "path_escape" {
		t.Fatalf("invalid path not rejected: %+v", violations)
	}
	if violations := EvaluateWorkspacePaths(workspace, []string{"cmd/new/nested.go"}, []string{"cmd/**"}, nil, nil, "base"); len(violations) != 0 {
		t.Fatalf("new nested allowed path rejected: %+v", violations)
	}
}
