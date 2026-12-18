package integration

import "testing"

func TestGateStates(t *testing.T) {
	base := Observation{ExpectedHead: "head", ActualHead: "head"}
	if got := Evaluate(base); got != "awaiting_approval" {
		t.Fatalf("unapproved open state = %s", got)
	}
	base.ApprovedHead = "head"
	base.ReviewApproved = true
	if got := Evaluate(base); got != "awaiting_approval" {
		t.Fatalf("missing CI state = %s", got)
	}
	base.IndependentCIPassed = true
	if got := Evaluate(base); got != "approved" {
		t.Fatalf("approved state = %s", got)
	}
	base.Merged = true
	if got := Evaluate(base); got != "rejected" {
		t.Fatalf("merged without commit = %s", got)
	}
	base.MergedCommit = "merge-sha"
	if got := Evaluate(base); got != "merged" {
		t.Fatalf("merged state = %s", got)
	}
	base.ApprovedHead = "stale"
	if got := Evaluate(base); got != "rejected" {
		t.Fatalf("merge with stale approval = %s", got)
	}
	if got := Evaluate(Observation{ExpectedHead: "", ActualHead: ""}); got != "reconciling" {
		t.Fatalf("missing expected head = %s", got)
	}
}
