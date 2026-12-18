package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveSandboxProfile(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "project.yaml"), []byte(`execution:
  profile: docker-sandbox
  sandbox:
    backend: docker-sandboxes
    image: example.invalid/opencode:latest
    writableAllowlist: [workspace, agent-home, tmp]
    egressAllowlist: [control-plane-inference, git-broker]
    resourceLimits: {cpu: "2", memory: 4Gi, timeout: 30m}
`), 0600); err != nil {
		t.Fatal(err)
	}
	profile, err := resolveSandboxProfile(work)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if profile.Backend != "docker-sandboxes" || profile.Image == "" {
		t.Fatalf("profile incomplete: %+v", profile)
	}
}

func TestResolveSandboxProfileFailsClosed(t *testing.T) {
	work := t.TempDir()
	if _, err := resolveSandboxProfile(work); err == nil {
		t.Fatal("missing project.yaml accepted")
	}
	if err := os.WriteFile(filepath.Join(work, "project.yaml"), []byte("execution:\n  sandbox: {backend: native-systemd, image: img, writableAllowlist: [workspace], resourceLimits: {cpu: \"1\", memory: 1Gi, timeout: 10m}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveSandboxProfile(work); err == nil {
		t.Fatal("unknown backend accepted")
	}
}
