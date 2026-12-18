package agentpolicy

import (
	"os"
	"path"
	"path/filepath"
	"strings"
)

type ProtectedPathAuthorization struct {
	Path         string `json:"path"`
	BaseRevision string `json:"baseRevision"`
	ChangeID     string `json:"changeId"`
}

type Violation struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

func MatchScope(pattern, repoPath string) bool {
	if pattern == repoPath {
		return true
	}
	if strings.HasSuffix(pattern, "/**") {
		prefix := strings.TrimSuffix(pattern, "/**")
		return repoPath == prefix || strings.HasPrefix(repoPath, prefix+"/")
	}
	matched, err := path.Match(pattern, repoPath)
	return err == nil && matched
}

func matchesAny(patterns []string, repoPath string) bool {
	for _, pattern := range patterns {
		if MatchScope(pattern, repoPath) {
			return true
		}
	}
	return false
}

// NormalizeAuthorization validates an explicit human-approved protected-path
// authorization. It names exact paths, never globs or a blanket exception.
func NormalizeAuthorization(auth ProtectedPathAuthorization) (ProtectedPathAuthorization, error) {
	normalized, err := NormalizeRepoPath(strings.TrimSpace(auth.Path), false)
	if err != nil {
		return ProtectedPathAuthorization{}, err
	}
	if strings.TrimSpace(auth.BaseRevision) == "" || strings.TrimSpace(auth.ChangeID) == "" {
		return ProtectedPathAuthorization{}, invalid("invalid_protected_authorization", "protected path authorization requires baseRevision and changeId")
	}
	return ProtectedPathAuthorization{Path: normalized, BaseRevision: strings.TrimSpace(auth.BaseRevision), ChangeID: strings.TrimSpace(auth.ChangeID)}, nil
}

func authorized(pathName, baseline string, authorizations []ProtectedPathAuthorization) bool {
	for _, auth := range authorizations {
		if auth.Path == pathName && baseline != "" && auth.BaseRevision == baseline && auth.ChangeID != "" {
			return true
		}
	}
	return false
}

// EvaluatePaths compares changed repository paths against the pinned role scopes.
func EvaluatePaths(changed []string, allowed, protected []string, authorizations []ProtectedPathAuthorization, baseline string) []Violation {
	violations := []Violation{}
	seen := map[string]bool{}
	for _, raw := range changed {
		normalized, err := NormalizeRepoPath(strings.TrimSpace(raw), false)
		if err != nil {
			key := raw + "|path_escape"
			if !seen[key] {
				seen[key] = true
				violations = append(violations, Violation{Path: raw, Reason: "path_escape"})
			}
			continue
		}
		if authorized(normalized, baseline, authorizations) {
			continue
		}
		if matchesAny(protected, normalized) {
			key := normalized + "|protected_path"
			if !seen[key] {
				seen[key] = true
				violations = append(violations, Violation{Path: normalized, Reason: "protected_path"})
			}
			continue
		}
		if len(allowed) == 0 || !matchesAny(allowed, normalized) {
			key := normalized + "|outside_allowed_scope"
			if !seen[key] {
				seen[key] = true
				violations = append(violations, Violation{Path: normalized, Reason: "outside_allowed_scope"})
			}
		}
	}
	return violations
}

func resolveWorkspacePath(workspace, relative string) (string, error) {
	root, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		root, err = filepath.Abs(workspace)
		if err != nil {
			return "", err
		}
	}
	target := filepath.Join(root, filepath.FromSlash(relative))
	// Resolve the nearest existing ancestor to catch symlinked directories even
	// when the changed file is new or was deleted.
	probe := target
	tail := []string{}
	for {
		resolved, err := filepath.EvalSymlinks(probe)
		if err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			cleaned := filepath.Clean(resolved)
			rel, relErr := filepath.Rel(root, cleaned)
			if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", invalid("path_escape", "path %q resolves outside the workspace", relative)
			}
			return filepath.ToSlash(rel), nil
		}
		if info, lerr := os.Lstat(probe); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", invalid("path_escape", "path %q crosses a broken symlink", relative)
		}
		if !os.IsNotExist(err) {
			// Permission errors and other resolution failures fail closed.
			return "", err
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", invalid("path_escape", "path %q cannot be resolved", relative)
		}
		tail = append(tail, filepath.Base(probe))
		probe = parent
	}
}

// EvaluateWorkspacePaths additionally resolves symlinks inside the worker's
// checkout so a symlink cannot disguise a protected or out-of-scope write.
func EvaluateWorkspacePaths(workspace string, changed []string, allowed, protected []string, authorizations []ProtectedPathAuthorization, baseline string) []Violation {
	violations := []Violation{}
	seen := map[string]bool{}
	add := func(v Violation) {
		key := v.Path + "|" + v.Reason
		if !seen[key] {
			seen[key] = true
			violations = append(violations, v)
		}
	}
	for _, raw := range changed {
		normalized, err := NormalizeRepoPath(strings.TrimSpace(raw), false)
		if err != nil {
			add(Violation{Path: raw, Reason: "path_escape"})
			continue
		}
		resolved, err := resolveWorkspacePath(workspace, normalized)
		if err != nil {
			add(Violation{Path: normalized, Reason: "path_escape"})
			continue
		}
		candidates := []string{normalized}
		if resolved != normalized {
			candidates = append(candidates, resolved)
		}
		for _, candidate := range candidates {
			for _, violation := range EvaluatePaths([]string{candidate}, allowed, protected, authorizations, baseline) {
				add(violation)
			}
		}
	}
	return violations
}
