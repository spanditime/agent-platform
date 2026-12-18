// Package isolation defines the swappable sandbox backend that confines an agent
// attempt to its allowed filesystem and network destinations. It keeps the
// execution-boundary concern independent of the transport (HTTP), storage
// (PostgreSQL) and provider SDKs, so the backend can be unit-tested against a
// deterministic fake and swapped for Docker Sandboxes in production.
package isolation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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
	// ErrUnavailableKit is returned when a required sandbox kit is missing.
	ErrUnavailableKit = errors.New("sandbox kit unavailable")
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
	Kit               string         `json:"kit" yaml:"kit"`
	Kits              []string       `json:"kits,omitempty" yaml:"kits,omitempty"`
	WritableAllowlist []string       `json:"writableAllowlist" yaml:"writableAllowlist"`
	EgressAllowlist   []string       `json:"egressAllowlist" yaml:"egressAllowlist"`
	ResourceLimits    ResourceLimits `json:"resourceLimits" yaml:"resourceLimits"`
	// Revision pins the manifest revision (SHA-256) that declared this profile.
	Revision string `json:"revision,omitempty" yaml:"-"`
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
	// Egress lists concrete hostname[:port] destinations resolved from the
	// profile's symbolic egressAllowlist entries for this attempt. When empty the
	// profile's egressAllowlist is used directly.
	Egress []string
}

// ExecOptions carries the environment and working directory for a sandboxed
// command. Values are passed to the backend without exposing secret material in
// the command arguments.
type ExecOptions struct {
	Workdir string
	Env     map[string]string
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

// EnvironmentRuntime is an optional Runtime extension that supports an explicit
// working directory and environment for a sandboxed command.
type EnvironmentRuntime interface {
	ExecWithOptions(ctx context.Context, handle Handle, options ExecOptions, args ...string) (ExecResult, error)
}

// Prober is an optional Runtime extension that runs preflight confinement
// checks against a launched sandbox and returns named negative-check outcomes.
type Prober interface {
	Probe(ctx context.Context, handle Handle, spec Spec) (map[string]bool, error)
}

// Reconciler is an optional Runtime extension that removes leftover sandboxes
// matching an ownership prefix and reports the cleaned identifiers.
type Reconciler interface {
	Reconcile(ctx context.Context, prefix string) ([]string, error)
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
	sum := sha256.Sum256(raw)
	profile.Revision = hex.EncodeToString(sum[:])
	if profile.Backend != BackendDockerSandboxes {
		return Profile{}, fmt.Errorf("%w: %q", ErrUnsupportedBackend, profile.Backend)
	}
	if strings.TrimSpace(profile.Kit) == "" {
		return Profile{}, fmt.Errorf("%w: missing kit", ErrUnavailableKit)
	}
	if strings.ContainsAny(profile.Kit, " \t\r\n") {
		return Profile{}, fmt.Errorf("%w: invalid kit reference", ErrUnavailableKit)
	}
	seenKits := map[string]bool{}
	for _, kit := range profile.Kits {
		if strings.TrimSpace(kit) == "" || strings.ContainsAny(kit, " \t\r\n") {
			return Profile{}, fmt.Errorf("%w: invalid mixin kit reference", ErrUnavailableKit)
		}
		if kit == profile.Kit || seenKits[kit] {
			return Profile{}, fmt.Errorf("%w: duplicate kit reference", ErrUnavailableKit)
		}
		seenKits[kit] = true
	}
	if len(profile.WritableAllowlist) == 0 {
		return Profile{}, errors.New("sandbox profile requires a writable allowlist")
	}
	if profile.ResourceLimits.Timeout == "" {
		return Profile{}, errors.New("sandbox profile requires a resource timeout")
	}
	if _, err := profile.TimeoutDuration(); err != nil {
		return Profile{}, err
	}
	if _, err := profile.CPUCount(); err != nil {
		return Profile{}, err
	}
	if err := profile.ValidateWritableAllowlist(); err != nil {
		return Profile{}, err
	}
	if profile.ResourceLimits.Memory == "" {
		return Profile{}, errors.New("sandbox profile requires a memory limit")
	}
	return profile, nil
}

// TimeoutDuration parses the profile's wall-clock timeout.
func (p Profile) TimeoutDuration() (time.Duration, error) {
	raw := strings.TrimSpace(p.ResourceLimits.Timeout)
	if raw == "" {
		return 0, errors.New("sandbox profile requires a resource timeout")
	}
	// Accept compact Go durations such as 30m or 1h30m; time.ParseDuration also
	// handles negative and zero values, which are rejected here.
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid sandbox resource timeout %q", p.ResourceLimits.Timeout)
	}
	return d, nil
}

// CPUCount parses and validates the profile's CPU limit for the sbx CLI.
func (p Profile) CPUCount() (int, error) {
	raw := strings.TrimSpace(p.ResourceLimits.CPU)
	cpus, err := strconv.Atoi(raw)
	if err != nil || cpus < 1 {
		return 0, fmt.Errorf("invalid sandbox CPU limit %q", p.ResourceLimits.CPU)
	}
	return cpus, nil
}

// MemoryLimit normalizes the profile memory limit to the binary-unit form sbx
// accepts (for example 4Gi becomes 4g).
func (p Profile) MemoryLimit() (string, error) {
	raw := strings.TrimSpace(p.ResourceLimits.Memory)
	if raw == "" {
		return "", errors.New("sandbox profile requires a memory limit")
	}
	lower := strings.ToLower(raw)
	switch {
	case strings.HasSuffix(lower, "gi"):
		lower = strings.TrimSuffix(lower, "gi") + "g"
	case strings.HasSuffix(lower, "mi"):
		lower = strings.TrimSuffix(lower, "mi") + "m"
	}
	digits := strings.TrimRight(lower, "gmk")
	if digits == "" {
		return "", fmt.Errorf("invalid sandbox memory limit %q", raw)
	}
	if _, err := strconv.ParseFloat(digits, 64); err != nil {
		return "", fmt.Errorf("invalid sandbox memory limit %q", raw)
	}
	if strings.HasSuffix(lower, "g") || strings.HasSuffix(lower, "m") || strings.HasSuffix(lower, "k") || digits == lower {
		return lower, nil
	}
	return "", fmt.Errorf("invalid sandbox memory limit %q", raw)
}

// ValidateWritableAllowlist checks that the profile declares only the known
// writable labels and includes the attempt workspace.
func (p Profile) ValidateWritableAllowlist() error {
	seen := map[string]bool{}
	var hasWorkspace bool
	for _, label := range p.WritableAllowlist {
		if seen[label] {
			return fmt.Errorf("duplicate sandbox writable allowlist label %q", label)
		}
		seen[label] = true
		switch label {
		case "workspace":
			hasWorkspace = true
		case "agent-home", "tmp":
		default:
			return fmt.Errorf("unknown sandbox writable allowlist label %q", label)
		}
	}
	if !hasWorkspace {
		return errors.New("sandbox writable allowlist must include workspace")
	}
	return nil
}

// EgressDestinations returns the concrete destinations to allow for this attempt.
func (s Spec) EgressDestinations() []string {
	if len(s.Egress) > 0 {
		return append([]string(nil), s.Egress...)
	}
	return append([]string(nil), s.Profile.EgressAllowlist...)
}

// WritableMounts returns the concrete host paths mapped from the profile's
// symbolic writable allowlist in declaration order.
func (s Spec) WritableMounts() ([]string, error) {
	paths := make([]string, 0, len(s.Profile.WritableAllowlist))
	for _, label := range s.Profile.WritableAllowlist {
		var path string
		switch label {
		case "workspace":
			path = s.Workspace
		case "agent-home":
			path = s.AgentHome
		case "tmp":
			path = s.TmpDir
		default:
			return nil, fmt.Errorf("unknown sandbox writable allowlist label %q", label)
		}
		if path == "" || !filepath.IsAbs(path) {
			return nil, fmt.Errorf("sandbox writable path for %q must be absolute", label)
		}
		paths = append(paths, filepath.Clean(path))
	}
	if len(paths) == 0 {
		return nil, errors.New("sandbox writable allowlist is empty")
	}
	return paths, nil
}

// Prepare creates the private writable directories required by the spec and
// verifies that the workspace and read-only roots exist before launch.
func (s Spec) Prepare() error {
	if s.Workspace == "" || !filepath.IsAbs(s.Workspace) {
		return errors.New("sandbox workspace must be absolute")
	}
	if _, err := s.WritableMounts(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.Workspace, 0700); err != nil {
		return err
	}
	if s.AgentHome != "" {
		if err := os.MkdirAll(s.AgentHome, 0700); err != nil {
			return err
		}
	}
	if s.TmpDir != "" {
		if err := os.MkdirAll(s.TmpDir, 0700); err != nil {
			return err
		}
	}
	for _, root := range s.ReadOnly {
		if root == "" || !filepath.IsAbs(root) {
			return fmt.Errorf("sandbox read-only root %q must be absolute", root)
		}
		if _, err := os.Stat(root); err != nil {
			return fmt.Errorf("sandbox read-only root unavailable: %w", err)
		}
	}
	return nil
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
	for _, allowed := range s.EgressDestinations() {
		if strings.EqualFold(allowed, dest) || strings.HasPrefix(dest, allowed) {
			return nil
		}
	}
	return &Violation{Reason: "egress_denied", Path: dest}
}
