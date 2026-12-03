package workspace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var shaPattern = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// Checkout prepares a disposable workspace at exactly the authorized commit.
// The caller owns root and must remove it after the attempt.
func Checkout(ctx context.Context, repositoryURL, commit, root, gitGrant, workerToken string) (string, error) {
	if !shaPattern.MatchString(commit) {
		return "", fmt.Errorf("invalid baseline commit")
	}
	if repositoryURL == "" {
		return "", fmt.Errorf("repository URL required")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	dir := filepath.Join(root, "source")
	cmd := exec.CommandContext(ctx, "git", "clone", "--no-checkout", "--", repositoryURL, dir)
	if gitGrant != "" {
		cmd.Env = GitGrantEnv(gitGrant, workerToken)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("clone: %w: %s", err, strings.TrimSpace(string(out)))
	}
	cmd = exec.CommandContext(ctx, "git", "-C", dir, "checkout", "--detach", commit)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("checkout baseline: %w: %s", err, strings.TrimSpace(string(out)))
	}
	cmd = exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("verify baseline: %w", err)
	}
	if strings.TrimSpace(string(out)) != commit {
		return "", fmt.Errorf("baseline mismatch")
	}
	if _, err := os.Stat(filepath.Join(dir, "flake.lock")); err != nil {
		return "", fmt.Errorf("pinned project flake required: %w", err)
	}
	return dir, nil
}

func GitGrantEnv(gitGrant, workerToken string) []string {
	env := make([]string, 0, len(os.Environ())+5)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GIT_CONFIG_") || strings.HasPrefix(entry, "GIT_ASKPASS=") || strings.HasPrefix(entry, "GIT_TERMINAL_PROMPT=") {
			continue
		}
		env = append(env, entry)
	}
	return append(env,
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=http.extraHeader",
		"GIT_CONFIG_VALUE_0=Authorization: Bearer "+gitGrant,
		"GIT_CONFIG_KEY_1=http.extraHeader",
		"GIT_CONFIG_VALUE_1=X-Agent-Worker: "+workerToken,
		"GIT_TERMINAL_PROMPT=0")
}
