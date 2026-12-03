package integration

import "testing"

func TestGateRejectsUnauthorizedMerge(t *testing.T) {
	base := Observation{ExpectedHead: "head", ActualHead: "head", Merged: true, MergedCommit: "merge"}
	if got := Evaluate(base); got != "rejected" {
		t.Fatalf("unapproved merge=%s", got)
	}
	base.ApprovedHead = "head"
	base.ReviewApproved = true
	if got := Evaluate(base); got != "rejected" {
		t.Fatalf("merge without independent CI=%s", got)
	}
	base.IndependentCIPassed = true
	if got := Evaluate(base); got != "merged" {
		t.Fatalf("authorized merge=%s", got)
	}
	base.ActualHead = "changed"
	if got := Evaluate(base); got != "reconciling" {
		t.Fatalf("changed head=%s", got)
	}
}
