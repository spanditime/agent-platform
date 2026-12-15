package projectbot

import "testing"

func TestParseScopes(t *testing.T) {
	scopes, err := ParseScopes([]string{ScopeReviewRead, ScopeRequestCreate, ScopeRequestCreate})
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 2 || scopes[0] != ScopeRequestCreate || scopes[1] != ScopeReviewRead {
		t.Fatalf("unexpected scopes %v", scopes)
	}
	for _, invalid := range []string{"admin:all", "approval:write", "merge:write", ""} {
		if _, err := ParseScopes([]string{invalid}); err == nil {
			t.Fatalf("scope %q was accepted", invalid)
		}
	}
	if _, err := ParseScopes(nil); err == nil {
		t.Fatal("empty scope list was accepted")
	}
}

func TestBranchPattern(t *testing.T) {
	if err := ValidateBranchPattern("bot/*"); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"bot", "bot/*/x", "*", "bot/../*", "/bot/*", "refs/heads/bot/*", "bot/ x/*"} {
		if err := ValidateBranchPattern(invalid); err == nil {
			t.Fatalf("pattern %q was accepted", invalid)
		}
	}
	if !BranchAllowed("bot/*", "bot/feature") || BranchAllowed("bot/*", "main") || BranchAllowed("bot/*", "bot/../main") {
		t.Fatal("branch pattern matching is wrong")
	}
}
