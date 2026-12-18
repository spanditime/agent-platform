package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spanditime/agent-platform/internal/adapters/opencode"
	"github.com/spanditime/agent-platform/internal/worker/isolation"
)

// resolveSandboxProfile reads project.yaml from the checked-out attempt workspace
// and parses its execution.sandbox profile. The profile is resolved at the attempt
// revision (not registration time), keeping project.yaml the single authority and
// pinning the sandbox policy to the commit being worked on. It fails closed when
// the manifest is absent, malformed, or names an unsupported backend.
func resolveSandboxProfile(work string) (isolation.Profile, error) {
	raw, err := os.ReadFile(filepath.Join(work, "project.yaml"))
	if err != nil {
		return isolation.Profile{}, fmt.Errorf("sandbox profile unavailable: %w", err)
	}
	return isolation.ParseProfile(raw)
}

func sandboxReadOnlyRoots() []string {
	if raw := strings.TrimSpace(os.Getenv("AP_SANDBOX_READONLY")); raw != "" {
		roots := []string{}
		for _, entry := range strings.Split(raw, string(os.PathListSeparator)) {
			entry = strings.TrimSpace(entry)
			if entry != "" {
				roots = append(roots, entry)
			}
		}
		return roots
	}
	// Docker Sandboxes agent kits (for example opencode + nix-direnv) carry
	// their own isolated Nix store. Mounting the host /nix/store over it breaks
	// the sandbox Nix profile, so read-only host mounts are opt-in via
	// AP_SANDBOX_READONLY rather than implicit.
	return []string{}
}

func urlHostPort(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Host
}

// resolveSandboxEgress maps the profile's symbolic egress allowlist entries to
// concrete hostname[:port] destinations for this attempt. Unknown symbolic labels
// fail closed rather than widening or silently ignoring the declared policy.
func resolveSandboxEgress(allowlist []string, job claim) ([]string, error) {
	destinations := []string{}
	seen := map[string]bool{}
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		destinations = append(destinations, value)
	}
	for _, entry := range allowlist {
		switch strings.TrimSpace(entry) {
		case "control-plane-inference":
			host := urlHostPort(job.InferenceURL)
			if host == "" {
				return nil, fmt.Errorf("sandbox egress control-plane-inference requires a valid inference URL")
			}
			add(host)
		case "git-broker":
			host := urlHostPort(job.GitURL)
			if host == "" {
				host = urlHostPort(job.RepositoryURL)
			}
			if host != "" {
				add(host)
			}
		case "approved-providers":
			// Provider traffic is brokered through the control-plane inference
			// endpoint; direct provider endpoints must be listed explicitly.
		default:
			value := strings.TrimSpace(entry)
			if strings.ContainsAny(value, " \t\r\n") {
				return nil, fmt.Errorf("invalid sandbox egress destination %q", entry)
			}
			if !strings.ContainsAny(value, ".:*") && !strings.HasPrefix(value, "[") {
				return nil, fmt.Errorf("unknown symbolic sandbox egress label %q", entry)
			}
			add(value)
		}
	}
	return destinations, nil
}

// buildSandboxSpec binds the resolved profile to the attempt's private
// directories and the pinned read-only runtime roots.
func buildSandboxSpec(work, root string, profile isolation.Profile, job claim) (isolation.Spec, time.Duration, error) {
	spec := isolation.Spec{
		Profile:   profile,
		Workspace: filepath.Clean(work),
		AgentHome: filepath.Join(root, "agent-home"),
		TmpDir:    filepath.Join(root, "tmp"),
		ReadOnly:  sandboxReadOnlyRoots(),
	}
	egress, err := resolveSandboxEgress(profile.EgressAllowlist, job)
	if err != nil {
		return isolation.Spec{}, 0, err
	}
	spec.Egress = egress
	timeout, err := profile.TimeoutDuration()
	if err != nil {
		return isolation.Spec{}, 0, err
	}
	if err := spec.Prepare(); err != nil {
		return isolation.Spec{}, 0, err
	}
	return spec, timeout, nil
}

func defaultSandboxRuntime() isolation.Runtime {
	return &isolation.Docker{HostDaemon: os.Getenv("SBX_DAEMON")}
}

func sandboxPrefix(workerID string) string {
	clean := strings.ToLower(strings.TrimSpace(workerID))
	if len(clean) >= 8 {
		return "ap-" + clean[:8] + "-"
	}
	return "ap-"
}

func execInSandbox(ctx context.Context, runtime isolation.Runtime, handle isolation.Handle, options isolation.ExecOptions, args ...string) (isolation.ExecResult, error) {
	if envRuntime, ok := runtime.(isolation.EnvironmentRuntime); ok {
		return envRuntime.ExecWithOptions(ctx, handle, options, args...)
	}
	return runtime.Exec(ctx, handle, args...)
}

func sandboxCommandExecutor(runtime isolation.Runtime, handle isolation.Handle) opencode.CommandFunc {
	return func(ctx context.Context, workdir string, env map[string]string, args ...string) (string, string, int, error) {
		result, err := execInSandbox(ctx, runtime, handle, isolation.ExecOptions{Workdir: workdir, Env: env}, args...)
		if err != nil {
			return result.Stdout, result.Stderr, result.ExitCode, err
		}
		return result.Stdout, result.Stderr, result.ExitCode, nil
	}
}

var _ = time.Second
