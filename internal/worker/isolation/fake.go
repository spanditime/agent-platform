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
	// AvailableError, when set, makes Launch fail closed as if the host daemon
	// were unreachable.
	AvailableError error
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

func (f *Fake) Stop(ctx context.Context, handle Handle) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.launched, handle.ID)
	return nil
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
