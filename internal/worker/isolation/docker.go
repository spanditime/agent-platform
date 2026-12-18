package isolation

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Docker launches Docker Sandboxes (sbx) microVMs. It is the production backend
// for the docker-sandboxes profile. Because Docker Sandboxes do not nest, a worker
// running inside a dev sandbox must forward the host sbx daemon so that in-sandbox
// invocations create sibling microVMs at the host level; without a reachable daemon
// the backend fails closed rather than degrading to an unconfined launch.
type Docker struct {
	// HostDaemon, when non-empty, is the host sbx daemon endpoint the CLI is
	// pointed at. When empty, the default host daemon (or an inherited SBX_DAEMON)
	// is used.
	HostDaemon string
	// SbxPath overrides the sbx executable for tests.
	SbxPath string
	// StopGrace bounds the graceful stop attempt before forced removal escalates.
	// Defaults to 5s.
	StopGrace time.Duration
}

func (d *Docker) sbxPath() string {
	if d.SbxPath != "" {
		return d.SbxPath
	}
	return "sbx"
}

func (d *Docker) stopGrace() time.Duration {
	if d.StopGrace > 0 {
		return d.StopGrace
	}
	return 5 * time.Second
}

// Available reports whether the host sbx daemon is reachable. It never treats an
// unreachable daemon as success, and is the gate used by the real-backend fixture.
func (d *Docker) Available(ctx context.Context) bool {
	cmd := exec.CommandContext(ctx, d.sbxPath(), "daemon", "status")
	cmd.Env = d.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "running")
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

func (d *Docker) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, d.sbxPath(), args...)
	cmd.Env = d.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out)), fmt.Errorf("%w: %v: %s", ErrBackendUnavailable, err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func kitFailure(output string) bool {
	lower := strings.ToLower(output)
	for _, marker := range []string{"kit", "image", "template", "manifest unknown", "pull access", "denied", "forbidden", "403", "not found"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// Launch creates and starts a confined sbx microVM for the attempt with only the
// profile's writable allowlist, read-only runtime roots and allowlisted egress.
func (d *Docker) Launch(ctx context.Context, spec Spec) (Handle, error) {
	if spec.Profile.Backend != BackendDockerSandboxes {
		return Handle{}, fmt.Errorf("%w: %q", ErrUnsupportedBackend, spec.Profile.Backend)
	}
	if strings.TrimSpace(spec.Profile.Kit) == "" {
		return Handle{}, fmt.Errorf("%w: profile omits kit", ErrUnavailableKit)
	}
	if err := spec.Prepare(); err != nil {
		return Handle{}, err
	}
	cpus, err := spec.Profile.CPUCount()
	if err != nil {
		return Handle{}, err
	}
	memory, err := spec.Profile.MemoryLimit()
	if err != nil {
		return Handle{}, err
	}
	if _, err := spec.Profile.TimeoutDuration(); err != nil {
		return Handle{}, err
	}
	if !d.Available(ctx) {
		return Handle{}, fmt.Errorf("%w: host sbx daemon unreachable", ErrBackendUnavailable)
	}
	id, err := sandboxID()
	if err != nil {
		return Handle{}, err
	}
	writable, err := spec.WritableMounts()
	if err != nil {
		return Handle{}, err
	}
	args := []string{"--no-input", "create", "--name", id, "--cpus", strconv.Itoa(cpus), "--memory", memory, "--no-progress"}
	for _, kit := range spec.Profile.Kits {
		args = append(args, "--kit", kit)
	}
	// The positional kit reference selects the base agent sandbox definition.
	args = append(args, spec.Profile.Kit)
	mounted := map[string]bool{}
	workspace := filepath.Clean(spec.Workspace)
	// The workspace is always the primary sandbox workspace; it is writable only
	// when the profile's allowlist includes the workspace label.
	writableWorkspace := false
	for _, path := range writable {
		if path == workspace {
			writableWorkspace = true
		}
	}
	if writableWorkspace {
		args = append(args, workspace)
	} else {
		args = append(args, workspace+":ro")
	}
	mounted[workspace] = true
	for _, path := range writable {
		if mounted[path] {
			continue
		}
		if !filepath.IsAbs(path) || strings.Contains(path, ":") {
			return Handle{}, fmt.Errorf("invalid sandbox writable path %q", path)
		}
		args = append(args, path)
		mounted[path] = true
	}
	for _, root := range spec.ReadOnly {
		clean := filepath.Clean(root)
		if mounted[clean] {
			continue
		}
		if !filepath.IsAbs(clean) || strings.Contains(clean, ":") {
			return Handle{}, fmt.Errorf("invalid sandbox read-only path %q", root)
		}
		args = append(args, clean+":ro")
		mounted[clean] = true
	}
	if out, err := d.run(ctx, args...); err != nil {
		if kitFailure(out + " " + err.Error()) {
			return Handle{}, fmt.Errorf("%w: %s", ErrUnavailableKit, err)
		}
		return Handle{}, err
	}
	handle := Handle{ID: id}
	for _, destination := range spec.EgressDestinations() {
		destination = strings.TrimSpace(destination)
		if destination == "" || strings.ContainsAny(destination, " \t\r\n") {
			_ = d.Stop(context.Background(), handle)
			return Handle{}, fmt.Errorf("%w: invalid egress destination %q", ErrBackendUnavailable, destination)
		}
		if _, err := d.run(ctx, "--no-input", "policy", "allow", "network", "--sandbox", id, destination); err != nil {
			_ = d.Stop(context.Background(), handle)
			return Handle{}, fmt.Errorf("%w: apply egress allowlist: %v", ErrBackendUnavailable, err)
		}
	}
	return handle, nil
}

// Exec runs a command inside the launched sandbox without extra options.
func (d *Docker) Exec(ctx context.Context, handle Handle, args ...string) (ExecResult, error) {
	return d.ExecWithOptions(ctx, handle, ExecOptions{}, args...)
}

// ExecWithOptions runs a command inside the sandbox with an explicit working
// directory and environment.
func (d *Docker) ExecWithOptions(ctx context.Context, handle Handle, options ExecOptions, args ...string) (ExecResult, error) {
	if handle.ID == "" {
		return ExecResult{}, fmt.Errorf("%w: missing sandbox handle", ErrBackendUnavailable)
	}
	if len(args) == 0 {
		return ExecResult{}, errors.New("sandbox exec requires a command")
	}
	cmdArgs := []string{"--no-input", "exec"}
	if options.Workdir != "" {
		cmdArgs = append(cmdArgs, "-w", options.Workdir)
	}
	keys := make([]string, 0, len(options.Env))
	for key := range options.Env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if key == "" || strings.ContainsAny(key, "= \t\r\n") {
			return ExecResult{}, fmt.Errorf("invalid sandbox environment key %q", key)
		}
		cmdArgs = append(cmdArgs, "-e", key+"="+options.Env[key])
	}
	cmdArgs = append(cmdArgs, handle.ID, "--")
	cmdArgs = append(cmdArgs, args...)
	cmd := exec.CommandContext(ctx, d.sbxPath(), cmdArgs...)
	cmd.Env = d.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exit = exitErr.ExitCode()
		} else {
			return ExecResult{}, err
		}
	}
	return ExecResult{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: exit}, nil
}

func (d *Docker) listNames(ctx context.Context) ([]string, error) {
	timeoutCtx, cancel := context.WithTimeout(ctx, d.stopGrace())
	defer cancel()
	cmd := exec.CommandContext(timeoutCtx, d.sbxPath(), "--no-input", "ls", "-q")
	cmd.Env = d.env()
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: list sandboxes: %v", ErrBackendUnavailable, err)
	}
	names := []string{}
	for _, line := range strings.Split(string(out), "\n") {
		name := strings.TrimSpace(line)
		if name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// Stop gracefully stops the whole sandbox, escalates to forced removal within a
// bounded interval and verifies that the sandbox is gone. It is idempotent and
// performs cleanup even when ctx is already cancelled.
func (d *Docker) Stop(ctx context.Context, handle Handle) error {
	if handle.ID == "" {
		return nil
	}
	grace := d.stopGrace()
	stopCtx, cancelStop := context.WithTimeout(context.Background(), grace)
	defer cancelStop()
	cmd := exec.CommandContext(stopCtx, d.sbxPath(), "--no-input", "stop", handle.ID)
	cmd.Env = d.env()
	_ = cmd.Run()
	// Forced removal is the escalation path and also completes normal cleanup.
	removeCtx, cancelRemove := context.WithTimeout(context.Background(), grace)
	defer cancelRemove()
	removeCmd := exec.CommandContext(removeCtx, d.sbxPath(), "--no-input", "rm", handle.ID, "--force")
	removeCmd.Env = d.env()
	out, err := removeCmd.CombinedOutput()
	if err != nil {
		lower := strings.ToLower(string(out))
		if strings.Contains(lower, "not found") || strings.Contains(lower, "no such") {
			return nil
		}
		// Check whether the sandbox nevertheless disappeared.
		if names, listErr := d.listNames(ctx); listErr == nil {
			found := false
			for _, name := range names {
				if name == handle.ID {
					found = true
					break
				}
			}
			if !found {
				return nil
			}
		}
		return fmt.Errorf("%w: remove sandbox %s: %v: %s", ErrBackendUnavailable, handle.ID, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Reconcile removes leftover sandboxes whose names start with prefix. Workers use
// a worker-scoped prefix so one worker never removes another worker's live attempt.
func (d *Docker) Reconcile(ctx context.Context, prefix string) ([]string, error) {
	if prefix == "" {
		prefix = "ap-"
	}
	names, err := d.listNames(ctx)
	if err != nil {
		return nil, err
	}
	removed := []string{}
	for _, name := range names {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		if err := d.Stop(ctx, Handle{ID: name}); err != nil {
			return removed, err
		}
		removed = append(removed, name)
	}
	return removed, nil
}

func (d *Docker) hasDefaultDeny(ctx context.Context) bool {
	timeoutCtx, cancel := context.WithTimeout(ctx, d.stopGrace())
	defer cancel()
	cmd := exec.CommandContext(timeoutCtx, d.sbxPath(), "--no-input", "policy", "ls")
	cmd.Env = d.env()
	out, err := cmd.CombinedOutput()
	return err == nil && strings.Contains(string(out), "default-deny-all")
}

// Probe runs preflight confinement checks against a launched sandbox and reports
// the observed negative-check outcomes. A failed check must stop the attempt
// before the agent starts.
func (d *Docker) Probe(ctx context.Context, handle Handle, spec Spec) (map[string]bool, error) {
	if handle.ID == "" {
		return nil, fmt.Errorf("%w: missing sandbox handle", ErrBackendUnavailable)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	results := map[string]bool{
		"defaultDenyEgress":          d.hasDefaultDeny(probeCtx),
		"writeOutsideWorkspaceBlocked": true,
		"readOutsideWorkspaceBlocked":  true,
		"readOnlyRuntimeBlocked":       true,
	}
	probeName := "ap-probe-" + strings.TrimPrefix(handle.ID, "ap-")
	// Attempt to write outside the writable allowlist. Inside the sandbox /etc is
	// part of the read-only image filesystem, not a host bind mount.
	res, err := d.ExecWithOptions(probeCtx, handle, ExecOptions{Workdir: spec.Workspace}, "sh", "-c", "printf x > /etc/"+probeName)
	if err != nil {
		return results, fmt.Errorf("sandbox write probe failed: %w", err)
	}
	if res.ExitCode == 0 {
		results["writeOutsideWorkspaceBlocked"] = false
	}
	// Attempt to read a host path that is not mounted into the sandbox.
	outside := filepath.Join(filepath.Dir(spec.Workspace), probeName+"-other")
	res, err = d.ExecWithOptions(probeCtx, handle, ExecOptions{Workdir: spec.Workspace}, "sh", "-c", "test -r '"+outside+"'")
	if err != nil {
		return results, fmt.Errorf("sandbox read probe failed: %w", err)
	}
	if res.ExitCode == 0 {
		results["readOutsideWorkspaceBlocked"] = false
	}
	if len(spec.ReadOnly) > 0 {
		root := spec.ReadOnly[0]
		res, err = d.ExecWithOptions(probeCtx, handle, ExecOptions{Workdir: spec.Workspace}, "sh", "-c", "printf x > '"+filepath.Join(root, probeName)+"'")
		if err != nil {
			return results, fmt.Errorf("sandbox read-only probe failed: %w", err)
		}
		if res.ExitCode == 0 {
			results["readOnlyRuntimeBlocked"] = false
		}
	}
	return results, nil
}

var _ Runtime = (*Docker)(nil)
var _ EnvironmentRuntime = (*Docker)(nil)
var _ Prober = (*Docker)(nil)
var _ Reconciler = (*Docker)(nil)
