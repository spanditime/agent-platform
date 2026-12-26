package changequeue

import (
	"strings"
	"testing"
)

func TestValidateDependencyGraphValidAndKnown(t *testing.T) {
	changes := []Change{
		{ID: "01-base", Tasks: []Task{{ID: "1.1"}}},
		{ID: "02-dependent", Dependencies: []string{"01-base"}, Tasks: []Task{{ID: "2.1", Dependencies: []string{"01-base:1.1", "00-archived"}}}},
	}
	if blockers := ValidateDependencyGraph(changes, map[string]bool{"00-archived": true}); len(blockers) != 0 {
		t.Fatalf("valid graph produced blockers: %v", blockers)
	}
}

func TestValidateDependencyGraphMissingReference(t *testing.T) {
	changes := []Change{
		{ID: "01-base", Tasks: []Task{{ID: "1.1", Dependencies: []string{"99-absent"}}}},
	}
	blockers := ValidateDependencyGraph(changes, nil)
	if len(blockers) != 1 || blockers[0].Kind != BlockerDependencyMissing || blockers[0].ChangeID != "01-base" || blockers[0].TaskID != "1.1" || !strings.Contains(blockers[0].Reason, "99-absent") {
		t.Fatalf("missing reference blockers = %v", blockers)
	}
}

func TestValidateDependencyGraphCycleBetweenChanges(t *testing.T) {
	changes := []Change{
		{ID: "01-a", Dependencies: []string{"02-b"}, Tasks: []Task{{ID: "1.1"}}},
		{ID: "02-b", Dependencies: []string{"01-a"}, Tasks: []Task{{ID: "2.1"}}},
	}
	blockers := ValidateDependencyGraph(changes, nil)
	if len(blockers) == 0 {
		t.Fatalf("cycle blockers = %v", blockers)
	}
	foundChangeCycle := false
	for _, blocker := range blockers {
		if blocker.Kind != BlockerDependencyCycle {
			t.Fatalf("unexpected blocker kind: %v", blockers)
		}
		if strings.Contains(blocker.Reason, "01-a") && strings.Contains(blocker.Reason, "02-b") {
			foundChangeCycle = true
		}
	}
	if !foundChangeCycle {
		t.Fatalf("cycle reason not deterministic/complete: %v", blockers)
	}
}

func TestValidateDependencyGraphCycleBetweenTasks(t *testing.T) {
	changes := []Change{
		{ID: "01-a", Tasks: []Task{{ID: "1.1", Dependencies: []string{"1.2"}}, {ID: "1.2", Dependencies: []string{"1.1"}}}},
	}
	blockers := ValidateDependencyGraph(changes, nil)
	if len(blockers) != 1 || blockers[0].Kind != BlockerDependencyCycle || blockers[0].TaskID == "" {
		t.Fatalf("task cycle blockers = %v", blockers)
	}
}
