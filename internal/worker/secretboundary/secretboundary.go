package secretboundary

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
)

const redacted = "[REDACTED]"

var fileName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// Redact replaces every known secret value with a fixed marker. Longer values
// are replaced first so a secret containing another secret cannot leak a tail.
func Redact(text string, secrets []string) string {
	values := uniqueSecrets(secrets)
	for _, value := range values {
		text = strings.ReplaceAll(text, value, redacted)
	}
	return text
}

func uniqueSecrets(secrets []string) []string {
	seen := map[string]bool{}
	values := make([]string, 0, len(secrets))
	for _, value := range secrets {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		values = append(values, value)
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	return values
}

// RedactJSON sanitizes an arbitrary result value before it becomes durable
// attempt state, including JSON-escaped forms of each secret value.
func RedactJSON(value any, secrets []string) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	for _, secret := range uniqueSecrets(secrets) {
		raw = bytes.ReplaceAll(raw, []byte(secret), []byte(redacted))
		escaped, err := json.Marshal(secret)
		if err == nil && len(escaped) >= 2 {
			inner := escaped[1 : len(escaped)-1]
			raw = bytes.ReplaceAll(raw, inner, []byte(redacted))
		}
	}
	if !json.Valid(raw) {
		return nil, errors.New("redacted result is not valid JSON")
	}
	return raw, nil
}

// WritePrivateFile creates a 0600 secret file inside a private directory at
// the approved process boundary. The directory must not be inside the agent
// workspace; callers choose a path outside the checkout.
func WritePrivateFile(dir, name, value string) (string, error) {
	if !fileName.MatchString(name) {
		return "", errors.New("invalid secret file name")
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return "", errors.New("absolute private secret directory required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("private secret directory permissions required")
	}
	path := filepath.Join(dir, name)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	if _, err = file.WriteString(value); err != nil {
		file.Close()
		os.Remove(path)
		return "", err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		os.Remove(path)
		return "", err
	}
	if err = file.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// RunProcess executes an approved test-step command with only secret file
// paths in its environment, never secret values in arguments or environment.
func RunProcess(ctx context.Context, workDir string, command []string, secretFiles map[string]string) (string, string, int, error) {
	if len(command) == 0 || command[0] == "" {
		return "", "", -1, errors.New("test step command required")
	}
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = workDir
	env := make([]string, 0, len(os.Environ())+len(secretFiles))
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "AP_SECRET_FILE_") {
			continue
		}
		env = append(env, entry)
	}
	for name, path := range secretFiles {
		env = append(env, "AP_SECRET_FILE_"+normalizeEnvName(name)+"="+path)
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", "", -1, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var runErr error
	select {
	case runErr = <-done:
	case <-ctx.Done():
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		runErr = <-done
		runErr = fmt.Errorf("test step cancelled: %w", ctx.Err())
	}
	code := 0
	if runErr != nil {
		code = -1
		var exit *exec.ExitError
		if errors.As(runErr, &exit) {
			code = exit.ExitCode()
		}
	}
	return stdout.String(), stderr.String(), code, runErr
}

func normalizeEnvName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}
