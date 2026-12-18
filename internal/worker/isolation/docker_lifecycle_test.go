package isolation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeSbx(t *testing.T, body string) (*Docker, string, string) {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "sbx.log")
	stateDir := filepath.Join(dir, "state")
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$SBX_LOG"
state="$SBX_STATE"
case "${1:-}" in
  --no-input) shift ;;
esac
cmd="${1:-}"
shift || true
case "$cmd" in
  daemon)
    echo "Status: running"
    ;;
  create)
    name=""
    while [ $# -gt 0 ]; do
      case "$1" in
        --name) name="$2"; shift 2 ;;
        --cpus|--memory|--template|--pull|--profile|--no-progress|--kit) shift 2 ;;
        *) shift ;;
      esac
    done
    echo "$name" >> "$state/sandboxes"
    ;;
  policy)
    case "${1:-}" in
      ls) echo "default-deny-all local all network: deny when no rule decides" ;;
      allow) shift 2 ;; # drop "allow network"
    esac
    ;;
  exec)
    workdir=""
    while [ $# -gt 0 ]; do
      case "$1" in
        -w) workdir="$2"; shift 2 ;;
        -e) shift 2 ;;
        --) shift; break ;;
        *) break ;;
      esac
    done
    sandbox="$1"; shift || true
    if [ "${1:-}" = "--" ]; then shift; fi
    case "$*" in
      *"/etc/"*|*"test -r"*|*"/nix"*) exit 1 ;;
    esac
    echo "exec:$sandbox:$workdir:$*"
    ;;
  stop)
    echo "stop-failed" >&2
    exit 1
    ;;
  rm)
    name="$1"
    if [ -f "$state/sandboxes" ]; then
      grep -Fxv "$name" "$state/sandboxes" >"$state/sandboxes.tmp" || true
      mv "$state/sandboxes.tmp" "$state/sandboxes"
    fi
    ;;
  ls)
    if [ -f "$state/sandboxes" ]; then cat "$state/sandboxes"; fi
    ;;
esac
` + body
	path := filepath.Join(dir, "sbx")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SBX_LOG", logPath)
	t.Setenv("SBX_STATE", stateDir)
	return &Docker{SbxPath: path, HostDaemon: "tcp://host.docker.internal:2375", StopGrace: 500 * time.Millisecond}, logPath, stateDir
}

func TestDockerLaunchBuildsConfinementAndStops(t *testing.T) {
	d, logPath, stateDir := fakeSbx(t, "")
	spec := testSpec(t)
	spec.Egress = []string{"127.0.0.1:8080", "api.example.com:443"}
	handle, err := d.Launch(context.Background(), spec)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	if !strings.HasPrefix(handle.ID, "ap-") {
		t.Fatalf("sandbox id = %q", handle.ID)
	}
	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(log)
	for _, want := range []string{
		"--name " + handle.ID,
		"--cpus 2",
		"--memory 4g",
		"--kit example.invalid/nix-direnv-kit:latest",
		"example.invalid/opencode:latest",
		spec.Workspace,
		spec.AgentHome,
		spec.TmpDir,
		spec.ReadOnly[0] + ":ro",
		"policy allow network --sandbox " + handle.ID + " 127.0.0.1:8080",
		"policy allow network --sandbox " + handle.ID + " api.example.com:443",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("sbx log missing %q:\n%s", want, text)
		}
	}
	if out, _ := os.ReadFile(filepath.Join(stateDir, "sandboxes")); !strings.Contains(string(out), handle.ID) {
		t.Fatalf("sandbox not created: %s", out)
	}
	if err := d.Stop(context.Background(), handle); err != nil {
		t.Fatalf("stop: %v", err)
	}
	log, _ = os.ReadFile(logPath)
	text = string(log)
	if !strings.Contains(text, "stop "+handle.ID) || !strings.Contains(text, "rm "+handle.ID+" --force") {
		t.Fatalf("stop did not escalate to forced removal:\n%s", text)
	}
	if out, _ := os.ReadFile(filepath.Join(stateDir, "sandboxes")); strings.Contains(string(out), handle.ID) {
		t.Fatalf("sandbox left behind: %s", out)
	}
}

func TestDockerReconcileRemovesOnlyOwnPrefix(t *testing.T) {
	d, logPath, stateDir := fakeSbx(t, "")
	if err := os.WriteFile(filepath.Join(stateDir, "sandboxes"), []byte("ap-1-worker-a\nother-live\nap-1-worker-b\n"), 0600); err != nil {
		t.Fatal(err)
	}
	removed, err := d.Reconcile(context.Background(), "ap-1-")
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if strings.Join(removed, ",") != "ap-1-worker-a,ap-1-worker-b" {
		t.Fatalf("removed = %v", removed)
	}
	remaining, _ := os.ReadFile(filepath.Join(stateDir, "sandboxes"))
	if strings.TrimSpace(string(remaining)) != "other-live" {
		t.Fatalf("remaining = %q", remaining)
	}
	log, _ := os.ReadFile(logPath)
	if !strings.Contains(string(log), "rm ap-1-worker-a --force") {
		t.Fatalf("reconcile did not force remove:\n%s", log)
	}
}

func TestDockerLaunchFailsClosed(t *testing.T) {
	t.Run("daemon unreachable", func(t *testing.T) {
		d, _, _ := fakeSbx(t, "")
		d.SbxPath = filepath.Join(t.TempDir(), "missing-sbx")
		if _, err := d.Launch(context.Background(), testSpec(t)); !errors.Is(err, ErrBackendUnavailable) {
			t.Fatalf("error = %v, want ErrBackendUnavailable", err)
		}
	})
	t.Run("kit unavailable", func(t *testing.T) {
		d, _, _ := fakeSbx(t, `
case "$cmd" in
  create) echo "manifest unknown: kit unavailable" >&2; exit 1 ;;
esac
`)
		if _, err := d.Launch(context.Background(), testSpec(t)); !errors.Is(err, ErrUnavailableKit) {
			t.Fatalf("error = %v, want ErrUnavailableKit", err)
		}
	})
	t.Run("invalid memory", func(t *testing.T) {
		spec := testSpec(t)
		spec.Profile.ResourceLimits.Memory = "lots"
		d := &Docker{}
		if _, err := d.Launch(context.Background(), spec); err == nil {
			t.Fatal("invalid memory accepted")
		}
	})
}

func TestDockerProbeAndExecOptions(t *testing.T) {
	d, logPath, _ := fakeSbx(t, "")
	spec := testSpec(t)
	handle, err := d.Launch(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	checks, err := d.Probe(context.Background(), handle, spec)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	for name, passed := range checks {
		if !passed {
			t.Fatalf("check %s failed: %v", name, checks)
		}
	}
	res, err := d.ExecWithOptions(context.Background(), handle, ExecOptions{Workdir: spec.Workspace, Env: map[string]string{"B": "2", "A": "1"}}, "echo", "ok")
	if err != nil || res.ExitCode != 0 || !strings.Contains(res.Stdout, "exec:") {
		t.Fatalf("exec = %+v err=%v", res, err)
	}
	log, _ := os.ReadFile(logPath)
	text := string(log)
	if !strings.Contains(text, "exec -w "+spec.Workspace+" -e A=1 -e B=2 "+handle.ID+" -- echo ok") {
		t.Fatalf("exec options not forwarded:\n%s", text)
	}
}
