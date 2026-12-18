package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spanditime/agent-platform/internal/worker/runtime"
)

// CommandFunc runs a command with an explicit working directory and environment.
// The worker supplies one that executes inside the attempt sandbox; nil keeps
// local process execution for unit tests and the disposable fixture.
type CommandFunc func(ctx context.Context, workdir string, env map[string]string, args ...string) (stdout, stderr string, exit int, err error)

type Adapter struct {
	Workspace string
	Home      string
	AuthEnv   map[string]string
	Executor  CommandFunc
}
type Result struct {
	BaselineCommit    string   `json:"baselineCommit"`
	ExecutableVersion string   `json:"executableVersion"`
	Output            string   `json:"output"`
	ErrorOutput       string   `json:"errorOutput"`
	ExitStatus        int      `json:"exitStatus"`
	Cancelled         bool     `json:"cancelled"`
	ChangedFiles      []string `json:"changedFiles"`
	HeadCommit        string   `json:"headCommit"`
}

func (a *Adapter) ExecuteClaim(ctx context.Context, baseline, providerID, model, inferenceURL, inferenceToken, prompt string) (Result, error) {
	if providerID == "" || model == "" || len(inferenceToken) != 64 || !strings.HasPrefix(inferenceURL, "http://127.0.0.1:") {
		return Result{}, errors.New("incomplete or non-loopback inference claim")
	}
	provider := "ap-" + strings.ToLower(strings.ReplaceAll(inferenceToken[:12], "_", "-"))
	packageName := "@opencode/ai/providers/openai-compatible"
	if providerID == "chatgpt" {
		packageName = "@opencode/ai/providers/openai/responses"
	}
	config := map[string]any{"$schema": "https://opencode.ai/config.json", "providers": map[string]any{provider: map[string]any{"name": "Agent Platform claim", "env": []string{"AP_INFERENCE_TOKEN"}, "package": packageName, "settings": map[string]string{"baseURL": inferenceURL}, "models": map[string]any{model: map[string]any{"modelID": model, "name": model, "limit": map[string]int{"context": 32768, "output": 8192}}}}}}
	configData, err := json.Marshal(config)
	if err != nil {
		return Result{}, err
	}
	configDir := filepath.Join(a.Home, "config", "opencode")
	if err = os.MkdirAll(configDir, 0700); err != nil {
		return Result{}, err
	}
	configPath := filepath.Join(configDir, "opencode.json")
	if err = os.WriteFile(configPath, configData, 0600); err != nil {
		return Result{}, err
	}
	defer os.Remove(configPath)
	if a.AuthEnv == nil {
		a.AuthEnv = map[string]string{}
	}
	a.AuthEnv["AP_INFERENCE_TOKEN"] = inferenceToken
	result, runErr := a.Execute(ctx, baseline, provider+"/"+model, prompt)
	result.Output = strings.ReplaceAll(result.Output, inferenceToken, "[REDACTED]")
	result.ErrorOutput = strings.ReplaceAll(result.ErrorOutput, inferenceToken, "[REDACTED]")
	if runErr != nil {
		runErr = errors.New(strings.ReplaceAll(runErr.Error(), inferenceToken, "[REDACTED]"))
	}
	return result, runErr
}

func New(workspace, home string, authEnv map[string]string) (*Adapter, error) {
	abs, err := filepath.Abs(workspace)
	if err != nil {
		return nil, err
	}
	if abs == "/" {
		return nil, errors.New("workspace root is not allowed")
	}
	resolvedHome, err := filepath.Abs(home)
	if err != nil || home == "" || resolvedHome == abs || strings.HasPrefix(resolvedHome, abs+string(filepath.Separator)) {
		return nil, errors.New("isolated agent home required outside workspace")
	}
	if err := os.MkdirAll(resolvedHome, 0700); err != nil {
		return nil, err
	}
	return &Adapter{Workspace: abs, Home: resolvedHome, AuthEnv: authEnv}, nil
}

func (a *Adapter) Run(ctx context.Context, args ...string) (string, error) {
	out, stderr, exit, err := a.command(ctx, args...)
	if err != nil {
		return "", fmt.Errorf("project devShell command exit %d: %w: %s", exit, err, strings.TrimSpace(stderr))
	}
	return out, nil
}

func (a *Adapter) Probe(ctx context.Context) (runtime.Capability, error) {
	return runtime.ProbeOpenCode(ctx, a)
}

func (a *Adapter) Execute(ctx context.Context, baseline, model, prompt string) (Result, error) {
	if model == "" || prompt == "" {
		return Result{}, errors.New("model and prompt required")
	}
	capability, err := a.Probe(ctx)
	if err != nil {
		return Result{}, err
	}
	out, stderr, exit, runErr := a.command(ctx, "opencode", "run", "--standalone", "--format", "json", "--model", model, prompt)
	result := Result{BaselineCommit: baseline, ExecutableVersion: capability.Version, Output: out, ErrorOutput: stderr, ExitStatus: exit, Cancelled: ctx.Err() != nil}
	result.ChangedFiles = []string{}
	if changed, err := exec.Command("git", "-C", a.Workspace, "status", "--porcelain=v1", "-z").Output(); err == nil {
		result.ChangedFiles = parsePorcelainZ(changed)
	}
	if head, err := exec.Command("git", "-C", a.Workspace, "rev-parse", "HEAD").Output(); err == nil {
		result.HeadCommit = strings.TrimSpace(string(head))
	}
	if runErr != nil && !result.Cancelled {
		return result, fmt.Errorf("OpenCode exit %d: %w", exit, runErr)
	}
	return result, ctx.Err()
}

func parsePorcelainZ(output []byte) []string {
	entries := strings.Split(string(output), "\x00")
	paths := []string{}
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		status := entry[:2]
		paths = append(paths, entry[3:])
		if status[0] == 'R' || status[0] == 'C' || status[1] == 'R' || status[1] == 'C' {
			if i+1 < len(entries) && entries[i+1] != "" {
				i++
				paths = append(paths, entries[i])
			}
		}
	}
	return paths
}

func (a *Adapter) command(ctx context.Context, args ...string) (string, string, int, error) {
	if len(args) == 0 {
		return "", "", -1, errors.New("empty command")
	}
	if err := ctx.Err(); err != nil {
		return "", "", -1, err
	}
	envMap := map[string]string{
		"HOME":            a.Home,
		"XDG_CONFIG_HOME": filepath.Join(a.Home, "config"),
		"XDG_DATA_HOME":   filepath.Join(a.Home, "data"),
		"XDG_CACHE_HOME":  filepath.Join(a.Home, "cache"),
	}
	for _, key := range []string{"PATH", "NIX_REMOTE", "NIX_CONFIG", "SSL_CERT_FILE", "TMPDIR"} {
		if value := os.Getenv(key); value != "" {
			envMap[key] = value
		}
	}
	for key, value := range a.AuthEnv {
		if key == "HOME" || strings.HasPrefix(key, "XDG_") || strings.Contains(key, "=") {
			return "", "", -1, fmt.Errorf("invalid agent environment key %q", key)
		}
		envMap[key] = value
	}
	fullArgs := append([]string{"develop", "path:" + a.Workspace, "--command"}, args...)
	if a.Executor != nil {
		stdout, stderr, exit, err := a.Executor(ctx, a.Workspace, envMap, append([]string{"nix"}, fullArgs...)...)
		if err != nil {
			if ctx.Err() != nil {
				return stdout, stderr, exit, ctx.Err()
			}
			return stdout, stderr, exit, err
		}
		if exit != 0 {
			return stdout, stderr, exit, fmt.Errorf("exit status %d", exit)
		}
		return stdout, stderr, 0, nil
	}
	command := exec.Command("nix", fullArgs...)
	command.Dir = a.Workspace
	for key, value := range envMap {
		command.Env = append(command.Env, key+"="+value)
	}
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		return "", "", -1, err
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			return stdout.String(), stderr.String(), 0, nil
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return stdout.String(), stderr.String(), exit.ExitCode(), err
		}
		return stdout.String(), stderr.String(), -1, err
	case <-ctx.Done():
		_ = syscall.Kill(-command.Process.Pid, syscall.SIGTERM)
		var err error
		select {
		case err = <-done:
		case <-time.After(5 * time.Second):
			_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
			err = <-done
		}
		if err == nil {
			return stdout.String(), stderr.String(), 0, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return stdout.String(), stderr.String(), exit.ExitCode(), ctx.Err()
		}
		return stdout.String(), stderr.String(), -1, ctx.Err()
	}
}
