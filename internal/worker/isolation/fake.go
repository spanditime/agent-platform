package isolation

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

// Fake is a deterministic sandbox backend used in adapter-contract and negative
// tests. It enforces the same declarative policy as a real backend — writable
// allowlist, read-only roots, default-deny egress, fail-closed launch — without a
// host sbx daemon, and tracks launched sandboxes so tests can assert cleanup.
type Fake struct {
	mu       sync.Mutex
	next     int
	launched map[string]Spec
	stopped  []string
	// AvailableError, when set, makes Launch fail closed as if the host daemon
	// were unreachable.
	AvailableError error
	// ProbeResults, when set, overrides the preflight negative-check results.
	ProbeResults map[string]bool
	// ProbeError, when set, makes preflight verification fail closed.
	ProbeError error
}

func NewFake() *Fake {
	return &Fake{launched: map[string]Spec{}}
}

func (f *Fake) Launch(ctx context.Context, spec Spec) (Handle, error) {
	if err := ctx.Err(); err != nil {
		return Handle{}, err
	}
	if f.AvailableError != nil {
		return Handle{}, fmt.Errorf("%w: %v", ErrBackendUnavailable, f.AvailableError)
	}
	if spec.Profile.Backend != BackendDockerSandboxes {
		return Handle{}, fmt.Errorf("%w: %q", ErrUnsupportedBackend, spec.Profile.Backend)
	}
	if spec.Profile.Image == "" {
		return Handle{}, fmt.Errorf("%w: profile omits image", ErrUnavailableImage)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	id := fmt.Sprintf("fake-%d", f.next)
	f.launched[id] = spec
	return Handle{ID: id}, nil
}

func (f *Fake) Exec(ctx context.Context, handle Handle, args ...string) (ExecResult, error) {
	if err := ctx.Err(); err != nil {
		return ExecResult{}, err
	}
	f.mu.Lock()
	spec, ok := f.launched[handle.ID]
	f.mu.Unlock()
	if !ok {
		return ExecResult{}, fmt.Errorf("%w: sandbox %q not launched", ErrBackendUnavailable, handle.ID)
	}
	// The fake models the sandbox's OS-level enforcement by interpreting the
	// command as an operation on a path or a network destination. Real backends
	// enforce this via mount and network policy rather than argument inspection.
	if len(args) >= 2 {
		op := args[0]
		target := args[1]
		switch op {
		case "write":
			if v := spec.EnforceWrite(target); v != nil {
				return ExecResult{ExitCode: 1, Stderr: v.Error()}, v
			}
		case "read":
			if v := spec.EnforceRead(target); v != nil {
				return ExecResult{ExitCode: 1, Stderr: v.Error()}, v
			}
		case "connect":
			if v := spec.EnforceEgress(target); v != nil {
				return ExecResult{ExitCode: 1, Stderr: v.Error()}, v
			}
		}
	}
	return ExecResult{ExitCode: 0, Stdout: strings.Join(args, " ")}, nil
}

func (f *Fake) ExecWithOptions(ctx context.Context, handle Handle, options ExecOptions, args ...string) (ExecResult, error) {
	_ = options
	return f.Exec(ctx, handle, args...)
}

func (f *Fake) Stop(ctx context.Context, handle Handle) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.launched[handle.ID]; ok {
		f.stopped = append(f.stopped, handle.ID)
	}
	delete(f.launched, handle.ID)
	return nil
}

// Probe reports preflight confinement check outcomes against the launched spec.
func (f *Fake) Probe(ctx context.Context, handle Handle, spec Spec) (map[string]bool, error) {
	if f.ProbeError != nil {
		return nil, f.ProbeError
	}
	f.mu.Lock()
	_, ok := f.launched[handle.ID]
	f.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("%w: sandbox %q not launched", ErrBackendUnavailable, handle.ID)
	}
	if f.ProbeResults != nil {
		out := map[string]bool{}
		for key, value := range f.ProbeResults {
			out[key] = value
		}
		return out, nil
	}
	outside := "/etc/ap-probe-outside"
	results := map[string]bool{
		"writeOutsideWorkspaceBlocked": spec.EnforceWrite(outside) != nil,
		"readOutsideWorkspaceBlocked":  spec.EnforceRead(outside) != nil,
		"egressDefaultDeny":            spec.EnforceEgress("unapproved.invalid:443") != nil,
	}
	if len(spec.ReadOnly) > 0 {
		results["readOnlyRuntimeBlocked"] = spec.EnforceWrite(spec.ReadOnly[0]+"/ap-probe") != nil
	} else {
		results["readOnlyRuntimeBlocked"] = true
	}
	return results, nil
}

// Reconcile removes all launched sandboxes matching prefix and returns their IDs.
func (f *Fake) Reconcile(ctx context.Context, prefix string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	removed := []string{}
	for id := range f.launched {
		if prefix == "" || strings.HasPrefix(id, prefix) {
			delete(f.launched, id)
			f.stopped = append(f.stopped, id)
			removed = append(removed, id)
		}
	}
	return removed, nil
}

// Stopped returns the IDs passed to Stop or Reconcile in order.
func (f *Fake) Stopped() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.stopped...)
}

// Leftover returns the IDs of sandboxes that were launched but never stopped.
// It models the reconciliation surface used to detect leaked sandboxes after a
// worker restart.
func (f *Fake) Leftover() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := make([]string, 0, len(f.launched))
	for id := range f.launched {
		ids = append(ids, id)
	}
	return ids
}

var _ Runtime = (*Fake)(nil)
var _ EnvironmentRuntime = (*Fake)(nil)
var _ Prober = (*Fake)(nil)
var _ Reconciler = (*Fake)(nil)
