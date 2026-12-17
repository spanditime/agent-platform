package changequeue

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseChangeArtifactAndApprovalErrors(t *testing.T) {
	base := func(approval string) map[string]string {
		files := map[string]string{
			"proposal.md":        "# Change\n- OPEN QUESTION: proposal question\n",
			"design.md":          "# Design\nUnresolved Question: design question\n",
			"tasks.md":           "- [ ] 1.1 Task\n- OPEN QUESTION: tasks question\n",
			"specs/cap/spec.md":  "# Spec\n- open question: spec question\n",
			"plan-approval.yaml": approval,
		}
		return files
	}
	validApproval := "apiVersion: platform/v1alpha1\nkind: PlanApproval\nchange: 06a-demo\napprovedBy: human-reviewer\napprovedAt: \"2026-12-16T12:00:00Z\"\n"
	change := ParseChange("06a-demo", base(validApproval))
	if !change.PlanApproved || change.ApprovalReason != "" || len(change.Questions) != 4 || change.Prefix != "06a" {
		t.Fatalf("unexpected change: %+v", change)
	}
	for name, approval := range map[string]string{
		"missing":       "",
		"malformed":     "change: [",
		"wrong version": "apiVersion: v2\nkind: PlanApproval\nchange: 06a-demo\napprovedBy: human\napprovedAt: \"2026-12-16T12:00:00Z\"\n",
		"wrong kind":    "apiVersion: platform/v1alpha1\nkind: Other\nchange: 06a-demo\napprovedBy: human\napprovedAt: \"2026-12-16T12:00:00Z\"\n",
		"wrong change":  strings.Replace(validApproval, "06a-demo", "07-other", 1),
		"no approver":   "apiVersion: platform/v1alpha1\nkind: PlanApproval\nchange: 06a-demo\napprovedAt: \"2026-12-16T12:00:00Z\"\n",
		"bad timestamp": "apiVersion: platform/v1alpha1\nkind: PlanApproval\nchange: 06a-demo\napprovedBy: human\napprovedAt: yesterday\n",
	} {
		parsed := ParseChange("06a-demo", base(approval))
		if parsed.PlanApproved || parsed.ApprovalReason == "" {
			t.Fatalf("%s approval accepted: %+v", name, parsed)
		}
	}
	empty := ParseChange("07-empty", map[string]string{"proposal.md": " \n"})
	if empty.Title != "" || len(empty.MissingArtifacts()) != 4 || empty.ApprovalReason != "plan approval marker missing" {
		t.Fatalf("empty change = %+v", empty)
	}
	// Invalid change directory names still parse deterministically with a fallback prefix.
	odd := ParseChange("invalid", map[string]string{"proposal.md": "no heading\n"})
	if odd.Prefix != "invalid" {
		t.Fatalf("fallback prefix = %q", odd.Prefix)
	}
}

func TestParseChangeTaskMetadataErrorsAndDeduplication(t *testing.T) {
	files := map[string]string{
		"proposal.md": "# Metadata\n<!-- agent-platform-change: dependsOn=02-b, 01-a, 02-b; conflictKeys=z, a, z -->\n",
		"tasks.md": `- [X] 1.1 Done task <!-- agent-platform-task: role=Bad_Role; secrets=BadSecret, good_secret; workloadKind=bugfix -->
- [ ] 1.2 Invalid role <!-- agent-platform-task: role=../escape -->
- [ ] 1.3 Invalid secret <!-- agent-platform-task: secrets=BAD SECRET -->
- [ ] 1.4 Duplicate deps <!-- agent-platform-task: dependsOn=02-b, 01-a, 02-b; conflictKeys=z, a; acceptance=one, one, two -->
- [ ] 1.5 Malformed metadata <!-- agent-platform-task: broken -->
- [ ] Task without number
`,
	}
	change := ParseChange("01-demo", files)
	if !reflect.DeepEqual(change.Dependencies, []string{"01-a", "02-b"}) || !reflect.DeepEqual(change.ConflictKeys, []string{"a", "z"}) {
		t.Fatalf("change metadata = %+v %+v", change.Dependencies, change.ConflictKeys)
	}
	if change.Tasks[0].WorkloadKind != "bugfix" || len(change.Tasks[0].RequiredSecrets) != 1 || change.Tasks[0].RequiredSecrets[0] != "good_secret" {
		t.Fatalf("first task = %+v", change.Tasks[0])
	}
	if change.Tasks[3].ID != "1.4" || !reflect.DeepEqual(change.Tasks[3].AcceptanceCriteria, []string{"one", "two"}) {
		t.Fatalf("dedup task = %+v", change.Tasks[3])
	}
	if change.Tasks[5].ID != "task-6" || change.Tasks[5].WorkloadKind != "development" {
		t.Fatalf("fallback task = %+v", change.Tasks[5])
	}
	reasons := []string{}
	for _, err := range change.Errors {
		reasons = append(reasons, err.Reason)
	}
	joined := strings.Join(reasons, "|")
	for _, want := range []string{"invalid role", "malformed task metadata", "invalid secret reference"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing error %q in %v", want, change.Errors)
		}
	}
}

func TestManifestBoundsAndBlockerOrdering(t *testing.T) {
	manifest, err := ParseProjectManifest("knowledge:\n  changes: /openspec/changes/\nexecution:\n  maxParallelAgents: 32\n")
	if err != nil || manifest.ChangesPath != "openspec/changes" || manifest.MaxParallelAgents != 32 {
		t.Fatalf("max manifest = %+v err=%v", manifest, err)
	}
	for _, raw := range []string{
		"knowledge:\n  changes: openspec\\changes\n",
		"knowledge:\n  changes: openspec/../changes\n",
		"execution:\n  maxParallelAgents: 33\n",
	} {
		if _, err := ParseProjectManifest(raw); err == nil {
			t.Fatalf("invalid manifest accepted: %q", raw)
		}
	}
	blocker := Blocker{Kind: BlockerPlanUnapproved, ChangeID: "02", TaskID: "1.1", Reason: "missing"}
	if blocker.Key() != "plan-unapproved|02|1.1|missing" {
		t.Fatalf("blocker key = %q", blocker.Key())
	}
	readiness := Evaluate(ReadinessInput{
		PlanApproved: true, RemainingTasks: 2, RoleAvailable: true, ModelAvailable: true,
		Blockers: []Blocker{
			{Kind: BlockerValidationFailed, Reason: "z"},
			{Kind: BlockerPlanUnapproved, Reason: "b"},
			{Kind: BlockerPlanUnapproved, Reason: "a"},
		},
	})
	if readiness.Kind != BlockerPlanUnapproved || readiness.Reason != "a" {
		t.Fatalf("blocker order = %+v", readiness)
	}
	defaultRole := Evaluate(ReadinessInput{PlanApproved: true, RemainingTasks: 1})
	if defaultRole.Kind != BlockerCapabilityUnavailable || !strings.Contains(defaultRole.Reason, "developer") {
		t.Fatalf("default role readiness = %+v", defaultRole)
	}
	sorted := Evaluate(ReadinessInput{PlanApproved: true, RemainingTasks: 1, RoleAvailable: true, ModelAvailable: true, MissingCapabilities: []string{"tool-use", "coding"}})
	if !strings.Contains(sorted.Reason, "coding, tool-use") {
		t.Fatalf("capability sorting = %+v", sorted)
	}
	deps := Evaluate(ReadinessInput{PlanApproved: true, RemainingTasks: 1, UndeliveredDependencies: []string{"03-c", "01-a"}})
	if !strings.Contains(deps.Reason, "01-a, 03-c") {
		t.Fatalf("dependency sorting = %+v", deps)
	}
}
