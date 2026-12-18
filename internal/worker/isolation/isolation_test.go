package isolation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func testSpec(t *testing.T) Spec {
	t.Helper()
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	agentHome := filepath.Join(root, "agent-home")
	tmp := filepath.Join(root, "tmp")
	for _, dir := range []string{workspace, agentHome, tmp} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	readOnly := filepath.Join(root, "nix-store")
	if err := os.MkdirAll(readOnly, 0755); err != nil {
		t.Fatal(err)
	}
	profile := Profile{
		Backend:           BackendDockerSandboxes,
		Kit:               "example.invalid/opencode:latest",
		Kits:              []string{"example.invalid/nix-direnv-kit:latest"},
		WritableAllowlist: []string{"workspace", "agent-home", "tmp"},
		EgressAllowlist:   []string{"control-plane-inference", "git-broker"},
		ResourceLimits:    ResourceLimits{CPU: "2", Memory: "4Gi", Timeout: "30m"},
	}
	return Spec{Profile: profile, Workspace: workspace, AgentHome: agentHome, TmpDir: tmp, ReadOnly: []string{readOnly}}
}

func TestFakeEnforcesWritableAllowlist(t *testing.T) {
	spec := testSpec(t)
	f := NewFake()
	handle, err := f.Launch(context.Background(), spec)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	inside := filepath.Join(spec.Workspace, "agent-result.txt")
	if result, err := f.Exec(context.Background(), handle, "write", inside); err != nil {
		t.Fatalf("write inside workspace denied: %v (%v)", result, err)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if result, err := f.Exec(context.Background(), handle, "write", outside); err == nil || result.ExitCode == 0 {
		t.Fatalf("write outside workspace allowed: result=%+v err=%v", result, err)
	}
}

func TestFakeEnforcesSymlinkEscape(t *testing.T) {
	spec := testSpec(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(spec.Workspace, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	f := NewFake()
	handle, err := f.Launch(context.Background(), spec)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	if result, err := f.Exec(context.Background(), handle, "write", filepath.Join(link, "secret")); err == nil {
		t.Fatalf("symlink escape write allowed: %+v", result)
	}
}

func TestFakeDeniesReadAnotherWorkspace(t *testing.T) {
	spec := testSpec(t)
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "secret"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	f := NewFake()
	handle, err := f.Launch(context.Background(), spec)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	if result, err := f.Exec(context.Background(), handle, "read", filepath.Join(other, "secret")); err == nil {
		t.Fatalf("read of another workspace allowed: %+v", result)
	}
	// Reading inside the read-only runtime and the writable workspace is allowed.
	if _, err := f.Exec(context.Background(), handle, "read", filepath.Join(spec.ReadOnly[0], "pkg")); err != nil {
		t.Fatalf("read within read-only runtime denied: %v", err)
	}
	if _, err := f.Exec(context.Background(), handle, "read", filepath.Join(spec.Workspace, "README.md")); err != nil {
		t.Fatalf("read within workspace denied: %v", err)
	}
}

func TestFakeEnforcesDefaultDenyEgress(t *testing.T) {
	spec := testSpec(t)
	f := NewFake()
	handle, err := f.Launch(context.Background(), spec)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	if _, err := f.Exec(context.Background(), handle, "connect", "control-plane-inference"); err != nil {
		t.Fatalf("approved egress denied: %v", err)
	}
	if result, err := f.Exec(context.Background(), handle, "connect", "example.evil.invalid:443"); err == nil {
		t.Fatalf("unapproved egress allowed: %+v", result)
	}
}

func TestFakeStopLeavesNoLeftover(t *testing.T) {
	spec := testSpec(t)
	f := NewFake()
	handle, err := f.Launch(context.Background(), spec)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	if err := f.Stop(context.Background(), handle); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if leftover := f.Leftover(); len(leftover) != 0 {
		t.Fatalf("leftover sandboxes after stop: %v", leftover)
	}
	// A sandbox that is never stopped is reported as leftover.
	handle2, err := f.Launch(context.Background(), spec)
	if err != nil {
		t.Fatalf("launch 2: %v", err)
	}
	if leftover := f.Leftover(); len(leftover) != 1 || leftover[0] != handle2.ID {
		t.Fatalf("leftover = %v, want [%s]", leftover, handle2.ID)
	}
}

func TestFakeLaunchRefusesUnknownBackend(t *testing.T) {
	spec := testSpec(t)
	spec.Profile.Backend = "native-systemd"
	f := NewFake()
	if _, err := f.Launch(context.Background(), spec); !errors.Is(err, ErrUnsupportedBackend) {
		t.Fatalf("unknown backend error = %v, want ErrUnsupportedBackend", err)
	}
}

func TestFakeLaunchRefusesUnavailableBackend(t *testing.T) {
	spec := testSpec(t)
	f := NewFake()
	f.AvailableError = errors.New("daemon down")
	if _, err := f.Launch(context.Background(), spec); !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("unavailable backend error = %v, want ErrBackendUnavailable", err)
	}
}

func TestFakeLaunchRefusesMissingKit(t *testing.T) {
	spec := testSpec(t)
	spec.Profile.Kit = ""
	f := NewFake()
	if _, err := f.Launch(context.Background(), spec); !errors.Is(err, ErrUnavailableKit) {
		t.Fatalf("missing kit error = %v, want ErrUnavailableKit", err)
	}
}

func TestDockerAvailableFailsClosedWithoutDaemon(t *testing.T) {
	d := &Docker{SbxPath: filepath.Join(t.TempDir(), "no-such-sbx")}
	if d.Available(context.Background()) {
		t.Fatal("unreachable host daemon reported available")
	}
	if _, err := d.Launch(context.Background(), testSpec(t)); !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("unreachable host daemon launch error = %v, want ErrBackendUnavailable", err)
	}
}

func TestParseProfile(t *testing.T) {
	manifest := []byte(`execution:
  profile: docker-sandbox
  sandbox:
    backend: docker-sandboxes
    kit: example.invalid/opencode:latest
    kits: [example.invalid/nix-direnv-kit:latest]
    writableAllowlist: [workspace, agent-home, tmp]
    egressAllowlist: [control-plane-inference, git-broker]
    resourceLimits: {cpu: "2", memory: 4Gi, timeout: 30m}
`)
	first, err := ParseProfile(manifest)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	second, err := ParseProfile(manifest)
	if err != nil {
		t.Fatalf("parse again: %v", err)
	}
	// Operator-local and control-plane attempts must resolve the same profile.
	if first.Backend != second.Backend || first.Kit != second.Kit || len(first.Kits) != len(second.Kits) || first.ResourceLimits != second.ResourceLimits {
		t.Fatalf("profile parity broken: %+v vs %+v", first, second)
	}
	if first.Backend != BackendDockerSandboxes || first.Kit == "" || len(first.WritableAllowlist) == 0 {
		t.Fatalf("profile incomplete: %+v", first)
	}
}

func TestParseProfileRejectsUnknownBackendAndMissingFields(t *testing.T) {
	for name, raw := range map[string]string{
		"unknown backend": `execution:
  sandbox: {backend: native-systemd, kit: kit, writableAllowlist: [workspace], resourceLimits: {cpu: "1", memory: 1Gi, timeout: 10m}}
`,
		"missing kit": `execution:
  sandbox: {backend: docker-sandboxes, writableAllowlist: [workspace], resourceLimits: {cpu: "1", memory: 1Gi, timeout: 10m}}
`,
		"missing allowlist": `execution:
  sandbox: {backend: docker-sandboxes, kit: kit, resourceLimits: {cpu: "1", memory: 1Gi, timeout: 10m}}
`,
		"missing timeout": `execution:
  sandbox: {backend: docker-sandboxes, kit: kit, writableAllowlist: [workspace], resourceLimits: {cpu: "1", memory: 1Gi}}
`,
	} {
		if _, err := ParseProfile([]byte(raw)); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}
