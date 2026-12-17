package projectbot

import "testing"

func TestScopeAndBranchBoundaries(t *testing.T) {
	scopes, err := ParseScopes([]string{" comment:write ", ScopeBranchPush, ScopeBranchPush})
	if err != nil || len(scopes) != 2 || scopes[0] != ScopeBranchPush || scopes[1] != ScopeCommentWrite {
		t.Fatalf("trimmed/dedup scopes = %v, %v", scopes, err)
	}
	if !HasScope(scopes, ScopeBranchPush) || HasScope(scopes, ScopeReviewRead) {
		t.Fatal("HasScope mismatch")
	}
	tooLong := make([]byte, 201)
	for i := range tooLong {
		tooLong[i] = 'a'
	}
	for _, invalid := range []string{string(tooLong), "bot//*", "bot/../*", "bot/*/*"} {
		if err := ValidateBranchPattern(invalid); err == nil {
			t.Fatalf("invalid pattern %q accepted", invalid)
		}
	}
	for _, branch := range []string{"", string(tooLong), "main", "bot//x", "refs/heads/bot/x", "bot/../main", "/bot/x", "bot/x/"} {
		if BranchAllowed("bot/*", branch) {
			t.Fatalf("unsafe branch %q allowed", branch)
		}
	}
	if !BranchAllowed("exact-branch", "exact-branch") || BranchAllowed("exact-branch", "other") {
		t.Fatal("exact branch matching is wrong")
	}
}
