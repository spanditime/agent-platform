package main

import (
	"encoding/json"
	"testing"
)

func TestParseWorkerCapabilitiesProfiles(t *testing.T) {
	for _, profile := range []string{"disposable-fixture", "docker-sandbox"} {
		raw, err := json.Marshal(map[string]string{
			"runtime":     "opencode",
			"profile":     profile,
			"environment": "nix-flake",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, code := parseWorkerCapabilities(raw); code != "" {
			t.Fatalf("profile %q rejected with %q", profile, code)
		}
	}
	for name, capabilities := range map[string]map[string]string{
		"unknown profile": {"runtime": "opencode", "profile": "unknown", "environment": "nix-flake"},
		"unknown runtime": {"runtime": "other", "profile": "docker-sandbox", "environment": "nix-flake"},
		"unknown env":     {"runtime": "opencode", "profile": "docker-sandbox", "environment": "other"},
	} {
		raw, err := json.Marshal(capabilities)
		if err != nil {
			t.Fatal(err)
		}
		if _, code := parseWorkerCapabilities(raw); code != "unsupported_capabilities" {
			t.Fatalf("%s code = %q, want unsupported_capabilities", name, code)
		}
	}
}
