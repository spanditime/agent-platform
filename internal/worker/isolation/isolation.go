// Package isolation defines the swappable sandbox backend that confines an agent
// attempt to its allowed filesystem and network destinations. It keeps the
// execution-boundary concern independent of the transport (HTTP), storage
// (PostgreSQL) and provider SDKs, so the backend can be unit-tested against a
// deterministic fake and swapped for Docker Sandboxes in production.
package isolation

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// BackendDockerSandboxes is the only currently supported sandbox backend.
const BackendDockerSandboxes = "docker-sandboxes"

var (
	// ErrUnsupportedBackend is returned when a profile names a backend the worker
	// does not implement. The attempt is refused rather than run unconfined.
	ErrUnsupportedBackend = errors.New("unsupported sandbox backend")
	// ErrBackendUnavailable is returned when the backend cannot initialize or its
	// host daemon is unreachable. The attempt fails closed.
	ErrBackendUnavailable = errors.New("sandbox backend unavailable")
	// ErrUnavailableImage is returned when a required sandbox image is missing.
	ErrUnavailableImage = errors.New("sandbox image unavailable")
)

// ResourceLimits bound the CPU, memory and wall-clock time of a sandboxed attempt.
type ResourceLimits struct {
	CPU     string `json:"cpu" yaml:"cpu"`
	Memory  string `json:"memory" yaml:"memory"`
	Timeout string `json:"timeout" yaml:"timeout"`
}

// Profile is the repository-declared sandbox profile. It is the single authority
// for how an attempt is confined, resolved from project.yaml at the attempt's
// project revision and enforced identically for operator-local and control-plane runs.
type Profile struct {
	Backend           string         `json:"backend" yaml:"backend"`
	Image             string         `json:"image" yaml:"image"`
	WritableAllowlist []string       `json:"writableAllowlist" yaml:"writableAllowlist"`
	EgressAllowlist   []string       `json:"egressAllowlist" yaml:"egressAllowlist"`
	ResourceLimits    ResourceLimits `json:"resourceLimits" yaml:"resourceLimits"`
}

// Spec is the fully resolved launch specification for one attempt. It binds the
// symbolic writable allowlist labels to concrete host paths and lists the
// read-only roots (pinned runtime, toolchain and Nix store inputs).
type Spec struct {
	Profile   Profile
	Workspace string   // writable: attempt workspace
	AgentHome string   // writable: private agent home
	TmpDir    string   // writable: private temporary directory
	ReadOnly  []string // read-only roots exposed to the sandbox
}

// Handle identifies a launched sandbox.
type Handle struct {
	ID string `json:"id"`
}

// ExecResult is the outcome of running a command inside a sandbox.
type ExecResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exitCode"`
}

// Runtime is the swappable sandbox backend. Implementations launch a confined
// attempt, run commands inside it and terminate it. A concrete backend must fail
// closed: when it cannot establish the boundary it returns an error rather than
// degrading to an unconfined launch.
type Runtime interface {
	// Launch starts a sandbox for the attempt and returns a handle. It fails
	// closed when the backend, profile or image is unavailable.
	Launch(ctx context.Context, spec Spec) (Handle, error)
	// Exec runs a command inside the launched sandbox.
	Exec(ctx context.Context, handle Handle, args ...string) (ExecResult, error)
	// Stop terminates the whole sandbox. It is idempotent.
	Stop(ctx context.Context, handle Handle) error
}

// ParseProfile parses a managed-project manifest (project.yaml) and returns its
// execution.sandbox profile. It rejects a manifest that names an unsupported
// backend, keeping project.yaml the single authority for the sandbox profile.
func ParseProfile(raw []byte) (Profile, error) {
	var doc struct {
		Execution struct {
			Profile string  `yaml:"profile"`
			Sandbox Profile `yaml:"sandbox"`
		} `yaml:"execution"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return Profile{}, fmt.Errorf("parse project manifest: %w", err)
	}
	profile := doc.Execution.Sandbox
	if profile.Backend != BackendDockerSandboxes {
		return Profile{}, fmt.Errorf("%w: %q", ErrUnsupportedBackend, profile.Backend)
	}
	if profile.Image == "" {
		return Profile{}, fmt.Errorf("%w: missing image", ErrUnavailableImage)
	}
	if len(profile.WritableAllowlist) == 0 {
		return Profile{}, errors.New("sandbox profile requires a writable allowlist")
	}
	if profile.ResourceLimits.Timeout == "" {
		return Profile{}, errors.New("sandbox profile requires a resource timeout")
	}
	return profile, nil
}

// Violation describes a declared-policy breach detected during enforcement.
type Violation struct {
	Reason string `json:"reason"`
	Path   string `json:"path,omitempty"`
}

func (v Violation) Error() string {
	if v.Path != "" {
		return v.Reason + ": " + v.Path
	}
	return v.Reason
}

func (s Spec) writableRoots() []string {
	return []string{s.Workspace, s.AgentHome, s.TmpDir}
}

func within(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// resolveExisting resolves the nearest existing ancestor of path, catching
// symlinked directories even when the leaf does not exist yet. It mirrors the
// workspace guard's symlink-escape detection.
func resolveExisting(path string) (string, bool) {
	probe := path
	tail := []string{}
	for {
		resolved, err := filepath.EvalSymlinks(probe)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return filepath.Clean(resolved), true
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", false
		}
		tail = append(tail, filepath.Base(probe))
		probe = parent
	}
}

// EnforceWrite reports whether an absolute host path may be written. Only paths
// inside the writable allowlist (workspace, agent home, tmp) are writable; a
// symlink that resolves outside the allowlist is an escape and is denied.
func (s Spec) EnforceWrite(path string) *Violation {
	clean := filepath.Clean(path)
	resolved, ok := resolveExisting(clean)
	if !ok {
		return &Violation{Reason: "symlink_escape", Path: path}
	}
	for _, root := range s.writableRoots() {
		if root != "" && within(filepath.Clean(root), resolved) {
			return nil
		}
	}
	// A path that is lexically inside the allowlist but resolves outside it is a
	// symlink escape, distinct from a direct write to an outside path.
	for _, root := range s.writableRoots() {
		if root != "" && within(filepath.Clean(root), clean) {
			return &Violation{Reason: "symlink_escape", Path: path}
		}
	}
	return &Violation{Reason: "write_outside_allowlist", Path: path}
}

// EnforceRead reports whether an absolute host path may be read. Reading is
// allowed within the writable allowlist and the read-only runtime roots; reading
// another attempt's workspace or host state outside those roots is denied.
func (s Spec) EnforceRead(path string) *Violation {
	resolved, ok := resolveExisting(filepath.Clean(path))
	if !ok {
		return &Violation{Reason: "symlink_escape", Path: path}
	}
	roots := append(s.writableRoots(), s.ReadOnly...)
	for _, root := range roots {
		if root != "" && within(filepath.Clean(root), resolved) {
			return nil
		}
	}
	return &Violation{Reason: "read_outside_allowlist", Path: path}
}

// EnforceEgress reports whether a network destination may be reached. The sandbox
// denies arbitrary egress by default and allows only destinations listed in the
// profile egress allowlist.
func (s Spec) EnforceEgress(destination string) *Violation {
	dest := strings.TrimSpace(destination)
	for _, allowed := range s.Profile.EgressAllowlist {
		if strings.EqualFold(allowed, dest) || strings.HasPrefix(dest, allowed) {
			return nil
		}
	}
	return &Violation{Reason: "egress_denied", Path: dest}
}
