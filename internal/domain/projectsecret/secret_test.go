package projectsecret

import "testing"

func TestValidationAndGrantTTL(t *testing.T) {
	for _, name := range []string{"external-api", "mcp_token", "a"} {
		if err := ValidateName(name); err != nil {
			t.Fatalf("rejected valid name %q: %v", name, err)
		}
	}
	for _, name := range []string{"", "Upper", "../escape", "has space", "x/y"} {
		if err := ValidateName(name); err == nil {
			t.Fatalf("accepted invalid name %q", name)
		}
	}
	if env, err := NormalizeEnvironment(""); err != nil || env != DefaultEnvironment {
		t.Fatalf("default env = %q err=%v", env, err)
	}
	if _, err := NormalizeEnvironment("bad/env"); err == nil {
		t.Fatal("accepted invalid environment")
	}
	if !ValidPurpose(PurposeTestStep) || !ValidPurpose(PurposeAgent) || ValidPurpose("approval") {
		t.Fatal("unexpected purpose validation")
	}
	if GrantTTL(0).Seconds() != 60 || GrantTTL(30).Seconds() != 30 || GrantTTL(999).Seconds() != 300 {
		t.Fatal("unexpected grant TTL bounds")
	}
	if !BackendAllowed(BackendLocal) || !BackendAllowed(BackendVault) || BackendAllowed("memory") {
		t.Fatal("unexpected backend validation")
	}
}
