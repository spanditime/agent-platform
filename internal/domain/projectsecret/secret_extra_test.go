package projectsecret

import "testing"

func TestEnvironmentAndTTLBoundaries(t *testing.T) {
	if env, err := NormalizeEnvironment("production-eu"); err != nil || env != "production-eu" {
		t.Fatalf("valid env = %q, %v", env, err)
	}
	for _, invalid := range []string{"Upper", "../escape", "env/name", "-start"} {
		if _, err := NormalizeEnvironment(invalid); err == nil {
			t.Fatalf("invalid env %q accepted", invalid)
		}
	}
	if GrantTTL(-1) != DefaultGrantTTL || GrantTTL(300) != MaxGrantTTL || GrantTTL(301) != MaxGrantTTL {
		t.Fatal("grant TTL boundary mismatch")
	}
	for _, name := range []string{"", "A", "../x", "has space"} {
		if ValidateName(name) == nil {
			t.Fatalf("invalid secret name %q accepted", name)
		}
	}
}
