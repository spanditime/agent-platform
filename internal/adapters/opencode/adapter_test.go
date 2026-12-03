package opencode

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProjectFlakeProbeAndFailure(t *testing.T) {
	fixture := os.Getenv("AP_TEST_PROJECT_FIXTURE")
	if fixture == "" {
		t.Skip("AP_TEST_PROJECT_FIXTURE not set")
	}
	workspace, err := filepath.Abs(fixture)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := New(workspace, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	capability, err := adapter.Probe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if capability.Version != "2.4.1" {
		t.Fatalf("OpenCode version %s", capability.Version)
	}
	result, err := adapter.Execute(ctx, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "invalid/none", "Respond with one word")
	if err == nil || result.ExitStatus == 0 || result.ExecutableVersion != capability.Version || !strings.Contains(result.Output, "error") {
		t.Fatalf("expected captured provider error, got result=%+v err=%v", result, err)
	}
}

func TestCancellationStopsProcessGroup(t *testing.T) {
	bin := t.TempDir()
	fixture := filepath.Join(bin, "nix")
	script := `#!/bin/sh
case "$*" in
  *"--version"*) echo 'opencode v2.4.1'; exit 0 ;;
  *"--help"*) echo '--format --standalone --model --agent'; exit 0 ;;
esac
sleep 60
`
	if err := os.WriteFile(fixture, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	adapter, err := New(t.TempDir(), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	result, err := adapter.Execute(ctx, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "local/coder", "test")
	if err == nil || !result.Cancelled || result.ExecutableVersion != "2.4.1" {
		t.Fatalf("cancel result=%+v err=%v", result, err)
	}
}
