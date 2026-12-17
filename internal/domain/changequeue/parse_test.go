package changequeue

import (
	"reflect"
	"testing"
)

func TestParseChangeCompleteAndMetadata(t *testing.T) {
	files := map[string]string{
		"proposal.md":        "# Proposal\n\n<!-- agent-platform-change: dependsOn=01-base, 02-base:1.1; conflictKeys=queue, api -->\n",
		"design.md":          "# Design\n",
		"plan-approval.yaml": "apiVersion: platform/v1alpha1\nkind: PlanApproval\nchange: 06a-demo\napprovedBy: human-reviewer\napprovedAt: \"2026-12-16T12:00:00Z\"\n",
		"tasks.md": `# Tasks
## 1. Implementation
- [ ] 1.1 First task <!-- agent-platform-task: dependsOn=01-base:1.1; conflictKeys=queue; acceptance=a,b; workloadKind=development; role=developer; secrets=api-token; futureKey=ignored -->
  - Acceptance: nested acceptance criterion
- [x] 1.2 Nested list parent
  - [ ] 1.2.1 Nested task <!-- agent-platform-task: conflictKeys=nested -->
- [ ] Custom task <!-- agent-platform-task: id=custom-id; acceptanceCriteria=manual -->
- [ ] 1.3 Protected task <!-- agent-platform-task: protectedPaths=project.yaml -->
`,
		"specs/capability/spec.md": "# Spec\n- OPEN QUESTION: Should the parser support something?\n",
	}
	change := ParseChange("06a-demo", files)
	if change.Title != "Proposal" || !change.PlanApproved || change.ApprovalReason != "" {
		t.Fatalf("unexpected change header: %+v", change)
	}
	for _, name := range []string{"proposal", "specs", "design", "tasks"} {
		if !change.Artifacts[name] {
			t.Fatalf("artifact %s missing: %+v", name, change.Artifacts)
		}
	}
	if !reflect.DeepEqual(change.Dependencies, []string{"01-base", "02-base:1.1"}) {
		t.Fatalf("dependencies = %v", change.Dependencies)
	}
	if !reflect.DeepEqual(change.ConflictKeys, []string{"api", "queue"}) {
		t.Fatalf("conflict keys = %v", change.ConflictKeys)
	}
	if len(change.Tasks) != 5 {
		t.Fatalf("tasks = %d: %+v", len(change.Tasks), change.Tasks)
	}
	first := change.Tasks[0]
	if first.ID != "1.1" || first.Checked || !reflect.DeepEqual(first.Dependencies, []string{"01-base:1.1"}) || !reflect.DeepEqual(first.ConflictKeys, []string{"queue"}) || !reflect.DeepEqual(first.AcceptanceCriteria, []string{"a", "b", "nested acceptance criterion"}) || first.WorkloadKind != "development" || first.RoleID != "developer" || !reflect.DeepEqual(first.RequiredSecrets, []string{"api-token"}) {
		t.Fatalf("first task = %+v", first)
	}
	if !change.Tasks[1].Checked || change.Tasks[2].ID != "1.2.1" || !reflect.DeepEqual(change.Tasks[2].ConflictKeys, []string{"nested"}) {
		t.Fatalf("nested tasks = %+v %+v", change.Tasks[1], change.Tasks[2])
	}
	if change.Tasks[3].ID != "custom-id" || !reflect.DeepEqual(change.Tasks[3].AcceptanceCriteria, []string{"manual"}) {
		t.Fatalf("custom task = %+v", change.Tasks[3])
	}
	if len(change.Tasks[4].ProtectedPaths) != 1 || change.Tasks[4].ProtectedPaths[0] != "project.yaml" {
		t.Fatalf("protected task = %+v", change.Tasks[4])
	}
	if len(change.Questions) != 1 || change.Questions[0].Source != "specs/capability/spec.md" {
		t.Fatalf("questions = %+v", change.Questions)
	}
	if len(change.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %+v", change.Errors)
	}
}

func TestParseChangeMalformedInputs(t *testing.T) {
	change := ParseChange("03-bad", map[string]string{
		"proposal.md": "# Bad\n<!-- agent-platform-change: broken -->\n",
		"tasks.md": `- [ ] Valid task
- [y] Unknown checkbox state
- [ ] 
- [ ] 1.1 Duplicate
- [ ] 1.1 Duplicate again
- [ ] Bad metadata <!-- agent-platform-task: broken -->
- [ ] Bad workload <!-- agent-platform-task: workloadKind=unknown -->
`,
	})
	if change.PlanApproved {
		t.Fatal("change without approval marker must be unapproved")
	}
	missing := change.MissingArtifacts()
	if !reflect.DeepEqual(missing, []string{"specs", "design"}) {
		t.Fatalf("missing = %v", missing)
	}
	if len(change.Errors) < 7 {
		t.Fatalf("expected parse errors, got %+v", change.Errors)
	}
	reasons := map[string]bool{}
	for _, err := range change.Errors {
		reasons[err.Reason] = true
	}
	for _, reason := range []string{"malformed checkbox", "task text missing", "duplicate task id 1.1", "malformed task metadata", "unknown workload kind unknown", "malformed change metadata"} {
		if !reasons[reason] {
			t.Fatalf("missing parse error %q in %+v", reason, change.Errors)
		}
	}
}

func TestParseProjectManifest(t *testing.T) {
	manifest, err := ParseProjectManifest("knowledge:\n  changes: openspec/changes\nmetadata:\n  id: x\nexecution:\n  maxParallelAgents: 3\n")
	if err != nil || manifest.ChangesPath != "openspec/changes" || manifest.MaxParallelAgents != 3 {
		t.Fatalf("manifest = %+v err=%v", manifest, err)
	}
	manifest, err = ParseProjectManifest("metadata:\n  id: x\n")
	if err != nil || manifest.ChangesPath != DefaultChangesPath || manifest.MaxParallelAgents != 1 {
		t.Fatalf("default manifest = %+v err=%v", manifest, err)
	}
	for _, invalid := range []string{"", "knowledge:\n  changes: ../escape\n", "execution:\n  maxParallelAgents: -1\n"} {
		if _, err := ParseProjectManifest(invalid); err == nil {
			t.Fatalf("expected manifest error for %q", invalid)
		}
	}
}

func TestEvaluateReadinessFirstFailure(t *testing.T) {
	base := ReadinessInput{PlanApproved: true, RemainingTasks: 1, RoleAvailable: true, ModelAvailable: true}
	if got := Evaluate(base); !got.Eligible || got.Reason != "" || got.Kind != "" {
		t.Fatalf("eligible = %+v", got)
	}
	cases := []struct {
		name string
		in   ReadinessInput
		kind string
	}{
		{"missing artifact", ReadinessInput{MissingArtifacts: []string{"specs"}}, BlockerMissingArtifact},
		{"plan", ReadinessInput{ApprovalReason: "missing approval"}, BlockerPlanUnapproved},
		{"dependency", ReadinessInput{PlanApproved: true, RemainingTasks: 1, UndeliveredDependencies: []string{"01-base"}}, BlockerDependencyNotDelivered},
		{"blocker", ReadinessInput{PlanApproved: true, RemainingTasks: 1, Blockers: []Blocker{{Kind: BlockerParseError, Reason: "bad"}}}, BlockerParseError},
		{"conflict", ReadinessInput{PlanApproved: true, RemainingTasks: 1, ActiveConflict: "queue"}, BlockerConflictKey},
		{"role", ReadinessInput{PlanApproved: true, RemainingTasks: 1}, BlockerCapabilityUnavailable},
		{"model", ReadinessInput{PlanApproved: true, RemainingTasks: 1, RoleAvailable: true}, BlockerCapabilityUnavailable},
		{"capability", ReadinessInput{PlanApproved: true, RemainingTasks: 1, RoleAvailable: true, ModelAvailable: true, MissingCapabilities: []string{"coding"}}, BlockerCapabilityUnavailable},
		{"secret", ReadinessInput{PlanApproved: true, RemainingTasks: 1, RoleAvailable: true, ModelAvailable: true, MissingSecrets: []string{"token"}}, BlockerSecretUnavailable},
	}
	for _, tc := range cases {
		got := Evaluate(tc.in)
		if got.Eligible || got.Kind != tc.kind {
			t.Fatalf("%s: %+v", tc.name, got)
		}
	}
	noWork := Evaluate(ReadinessInput{PlanApproved: true, RemainingTasks: 0})
	if noWork.Eligible || noWork.Reason != "no remaining tasks" {
		t.Fatalf("no work = %+v", noWork)
	}
}
