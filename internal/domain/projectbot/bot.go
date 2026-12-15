package projectbot

import (
	"errors"
	"sort"
	"strings"
)

const (
	ScopeRequestCreate = "request:create"
	ScopeBranchPush    = "branch:push"
	ScopeCommentWrite  = "comment:write"
	ScopeReviewRead    = "review:read"
)

var validScopes = map[string]bool{
	ScopeRequestCreate: true,
	ScopeBranchPush:    true,
	ScopeCommentWrite:  true,
	ScopeReviewRead:    true,
}

// ParseScopes validates the explicit bot scope vocabulary. Administrator,
// approval, merge, policy and worker scopes are intentionally absent.
func ParseScopes(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, errors.New("bot requires at least one scope")
	}
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if !validScopes[value] {
			return nil, errors.New("unknown bot scope: " + value)
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result, nil
}

func HasScope(scopes []string, required string) bool {
	for _, scope := range scopes {
		if scope == required {
			return true
		}
	}
	return false
}

// ValidateBranchPattern accepts a safe feature-branch glob. Only a trailing
// "*" wildcard is supported; traversal, absolute refs and protected stable
// refs are rejected by callers using BranchAllowed.
func ValidateBranchPattern(pattern string) error {
	if pattern == "" || pattern == "*" || len(pattern) > 200 || strings.ContainsAny(pattern, " \t\r\n~^:?[]\\") || strings.Contains(pattern, "..") || strings.Contains(pattern, "//") || strings.HasPrefix(pattern, "/") || strings.HasSuffix(pattern, "/") || strings.HasPrefix(pattern, "refs/") {
		return errors.New("invalid bot branch pattern")
	}
	if strings.Count(pattern, "*") > 1 || (strings.Contains(pattern, "*") && !strings.HasSuffix(pattern, "*")) {
		return errors.New("invalid bot branch pattern")
	}
	if !strings.HasSuffix(pattern, "*") {
		return errors.New("bot branch pattern must end with *")
	}
	return nil
}

func BranchAllowed(pattern, branch string) bool {
	if branch == "" || len(branch) > 200 || strings.ContainsAny(branch, " \t\r\n~^:?[]\\") || strings.Contains(branch, "..") || strings.Contains(branch, "//") || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") || strings.HasPrefix(branch, "refs/") {
		return false
	}
	if !strings.HasSuffix(pattern, "*") {
		return branch == pattern
	}
	return strings.HasPrefix(branch, strings.TrimSuffix(pattern, "*"))
}
