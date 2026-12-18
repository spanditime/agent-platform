package isolation

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Docker launches Docker Sandboxes (sbx) microVMs. It is the production backend
// for the docker-sandboxes profile. Because Docker Sandboxes do not nest, a worker
// running inside a dev sandbox must forward the host sbx daemon so that in-sandbox
// invocations create sibling microVMs at the host level; without a reachable daemon
// the backend fails closed rather than degrading to an unconfined launch.
type Docker struct {
	// HostDaemon, when non-empty, is the host sbx daemon endpoint the CLI is
	// pointed at. When empty, the default host daemon is used.
	HostDaemon string
	// SbxPath overrides the sbx executable for tests.
	SbxPath string
}

func (d *Docker) sbxPath() string {
	if d.SbxPath != "" {
		return d.SbxPath
	}
	return "sbx"
}

// Available reports whether the host sbx daemon is reachable. It never treats an
// unreachable daemon as success, and is the gate used by the real-backend fixture.
func (d *Docker) Available(ctx context.Context) bool {
	cmd := exec.CommandContext(ctx, d.sbxPath(), "version")
	cmd.Env = d.env()
	if err := cmd.Run(); err != nil {
		return false
	}
	return true
}

func (d *Docker) env() []string {
	env := os.Environ()
	if d.HostDaemon == "" {
		return env
	}
	filtered := env[:0]
	for _, entry := range env {
		if strings.HasPrefix(entry, "SBX_DAEMON=") {
			continue
		}
		filtered = append(filtered, entry)
	}
	return append(filtered, "SBX_DAEMON="+d.HostDaemon)
}

func sandboxID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "ap-" + hex.EncodeToString(b[:8]), nil
}

func (d *Docker) Launch(ctx context.Context, spec Spec) (Handle, error) {
	if spec.Profile.Backend != BackendDockerSandboxes {
		return Handle{}, fmt.Errorf("%w: %q", ErrUnsupportedBackend, spec.Profile.Backend)
	}
	if spec.Profile.Image == "" {
		return Handle{}, fmt.Errorf("%w: profile omits image", ErrUnavailableImage)
	}
	if !d.Available(ctx) {
		return Handle{}, fmt.Errorf("%w: host sbx daemon unreachable", ErrBackendUnavailable)
	}
	id, err := sandboxID()
	if err != nil {
		return Handle{}, err
	}
	args := []string{"run", spec.Profile.Image, "--name", id}
	for _, writable := range spec.Profile.WritableAllowlist {
		args = append(args, "--writable", writable)
	}
	for _, egress := range spec.Profile.EgressAllowlist {
		args = append(args, "--allow", egress)
	}
	args = append(args,
		"--cpu", spec.Profile.ResourceLimits.CPU,
		"--memory", spec.Profile.ResourceLimits.Memory,
		"--timeout", spec.Profile.ResourceLimits.Timeout,
		"--workspace", spec.Workspace,
	)
	cmd := exec.CommandContext(ctx, d.sbxPath(), args...)
	cmd.Env = d.env()
	if out, err := cmd.CombinedOutput(); err != nil {
		return Handle{}, fmt.Errorf("%w: launch: %v: %s", ErrBackendUnavailable, err, strings.TrimSpace(string(out)))
	}
	return Handle{ID: id}, nil
}

func (d *Docker) Exec(ctx context.Context, handle Handle, args ...string) (ExecResult, error) {
	if handle.ID == "" {
		return ExecResult{}, fmt.Errorf("%w: missing sandbox handle", ErrBackendUnavailable)
	}
	cmdArgs := append([]string{"exec", handle.ID, "--"}, args...)
	cmd := exec.CommandContext(ctx, d.sbxPath(), cmdArgs...)
	cmd.Env = d.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exit = exitErr.ExitCode()
		} else {
			return ExecResult{}, err
		}
	}
	return ExecResult{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: exit}, nil
}

func (d *Docker) Stop(ctx context.Context, handle Handle) error {
	if handle.ID == "" {
		return nil
	}
	cmd := exec.CommandContext(ctx, d.sbxPath(), "rm", handle.ID, "--force")
	cmd.Env = d.env()
	_ = cmd.Run()
	return nil
}
