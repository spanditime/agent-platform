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
	"sync"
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
	// ReasoningEffort optionally sets an OpenAI-compatible reasoning_effort
	// body field on the claim model (for example "low"). Empty leaves the
	// provider default unchanged.
	ReasoningEffort string

	redactionTokens []string
}

type Result struct {
	BaselineCommit    string         `json:"baselineCommit"`
	ExecutableVersion string         `json:"executableVersion"`
	Output            string         `json:"output"`
	ErrorOutput       string         `json:"errorOutput"`
	ExitStatus        int            `json:"exitStatus"`
	Cancelled         bool           `json:"cancelled"`
	ChangedFiles      []string       `json:"changedFiles"`
	HeadCommit        string         `json:"headCommit"`
	SessionID         string         `json:"sessionId,omitempty"`
	SessionState      string         `json:"sessionState,omitempty"`
	SessionEvents     []SessionEvent `json:"sessionEvents,omitempty"`
}

// SessionEvent is a bounded summary of one newline-delimited OpenCode event.
type SessionEvent struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId,omitempty"`
	Message   string `json:"message,omitempty"`
}

const (
	SessionRunning    = "running"
	SessionCompleted  = "completed"
	SessionCancelled  = "cancelled"
	SessionFailed     = "failed"
	SessionTerminated = "terminated"
)

// Session is the worker-owned handle for one OpenCode conversation. It records
// the session identifier, bounded events and final state, and lets the worker
// continue or resume the same conversation after a check failure or interruption.
type Session struct {
	adapter *Adapter
	mu      sync.Mutex

	Baseline       string
	Model          string
	ID             string
	State          string
	Events         []SessionEvent
	originalPrompt string
	cancel         context.CancelFunc
}

// ConfigureClaim writes the attempt-scoped provider configuration into the
// isolated agent home and injects only the attempt inference token. The returned
// cleanup removes the config and redaction token when the attempt ends.
func (a *Adapter) ConfigureClaim(providerID, model, inferenceURL, inferenceToken string) (string, func(), error) {
	if providerID == "" || model == "" || len(inferenceToken) != 64 || !strings.HasPrefix(inferenceURL, "http://127.0.0.1:") {
		return "", nil, errors.New("incomplete or non-loopback inference claim")
	}
	provider := "ap-" + strings.ToLower(strings.ReplaceAll(inferenceToken[:12], "_", "-"))
	packageName := "@opencode/ai/providers/openai-compatible"
	if providerID == "chatgpt" {
		packageName = "@opencode/ai/providers/openai/responses"
	}
	modelConfig := map[string]any{"modelID": model, "name": model, "limit": map[string]int{"context": 32768, "output": 8192}}
	if a.ReasoningEffort != "" && providerID != "chatgpt" {
		modelConfig["body"] = map[string]string{"reasoning_effort": a.ReasoningEffort}
	}
	config := map[string]any{"$schema": "https://opencode.ai/config.json", "providers": map[string]any{provider: map[string]any{"name": "Agent Platform claim", "env": []string{"AP_INFERENCE_TOKEN"}, "package": packageName, "settings": map[string]string{"baseURL": inferenceURL}, "models": map[string]any{model: modelConfig}}}}
	configData, err := json.Marshal(config)
	if err != nil {
		return "", nil, err
	}
	configDir := filepath.Join(a.Home, "config", "opencode")
	if err = os.MkdirAll(configDir, 0700); err != nil {
		return "", nil, err
	}
	configPath := filepath.Join(configDir, "opencode.json")
	if err = os.WriteFile(configPath, configData, 0600); err != nil {
		return "", nil, err
	}
	if a.AuthEnv == nil {
		a.AuthEnv = map[string]string{}
	}
	previousToken, hadToken := a.AuthEnv["AP_INFERENCE_TOKEN"]
	a.AuthEnv["AP_INFERENCE_TOKEN"] = inferenceToken
	a.redactionTokens = append(a.redactionTokens, inferenceToken)
	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			_ = os.Remove(configPath)
			if hadToken {
				a.AuthEnv["AP_INFERENCE_TOKEN"] = previousToken
			} else {
				delete(a.AuthEnv, "AP_INFERENCE_TOKEN")
			}
			tokens := a.redactionTokens[:0]
			for _, token := range a.redactionTokens {
				if token != inferenceToken {
					tokens = append(tokens, token)
				}
			}
			a.redactionTokens = tokens
		})
	}
	return provider + "/" + model, cleanup, nil
}

func (a *Adapter) ExecuteClaim(ctx context.Context, baseline, providerID, model, inferenceURL, inferenceToken, prompt string) (Result, error) {
	modelRef, cleanup, err := a.ConfigureClaim(providerID, model, inferenceURL, inferenceToken)
	if err != nil {
		return Result{}, err
	}
	defer cleanup()
	_, result, err := a.StartSession(ctx, baseline, modelRef, prompt)
	return result, err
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

// Execute runs one controlled OpenCode session for a prompt.
func (a *Adapter) Execute(ctx context.Context, baseline, model, prompt string) (Result, error) {
	_, result, err := a.StartSession(ctx, baseline, model, prompt)
	return result, err
}

// StartSession creates a worker-owned session, sends the initial prompt and
// returns the session handle and captured result.
func (a *Adapter) StartSession(ctx context.Context, baseline, model, prompt string) (*Session, Result, error) {
	if model == "" || prompt == "" {
		return nil, Result{}, errors.New("model and prompt required")
	}
	session := &Session{adapter: a, Baseline: baseline, Model: model, originalPrompt: prompt, State: SessionRunning, Events: []SessionEvent{}}
	result, err := session.run(ctx, prompt, "")
	return session, result, err
}

// Continue sends a follow-up prompt in the same session, restoring the original
// attempt context if the session identifier was never captured.
func (s *Session) Continue(ctx context.Context, prompt string) (Result, error) {
	return s.Resume(ctx, prompt)
}

// Resume continues the existing OpenCode session after a fix or interruption.
func (s *Session) Resume(ctx context.Context, prompt string) (Result, error) {
	s.mu.Lock()
	sessionID := s.ID
	original := s.originalPrompt
	s.mu.Unlock()
	if strings.TrimSpace(prompt) == "" {
		return Result{}, errors.New("resume prompt required")
	}
	if sessionID == "" && original != "" {
		prompt = original + "\n\n" + prompt
	}
	return s.run(ctx, prompt, sessionID)
}

// Cancel requests termination of the currently running session command.
func (s *Session) Cancel() error {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// Terminate cancels any running command and marks an active session terminated.
func (s *Session) Terminate() error {
	s.mu.Lock()
	cancel := s.cancel
	if s.State == SessionRunning || s.State == "" {
		s.State = SessionTerminated
	}
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// Snapshot returns the current session identifier, state and event history.
func (s *Session) Snapshot() (string, string, []SessionEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ID, s.State, append([]SessionEvent(nil), s.Events...)
}

func (s *Session) run(parent context.Context, prompt, sessionID string) (Result, error) {
	if s.adapter == nil {
		return Result{}, errors.New("session has no adapter")
	}
	ctx, cancel := context.WithCancel(parent)
	s.mu.Lock()
	s.cancel = cancel
	s.State = SessionRunning
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		if s.cancel != nil {
			s.cancel = nil
		}
		s.mu.Unlock()
	}()
	result, newEvents, err := s.adapter.execute(ctx, s.Baseline, s.Model, prompt, sessionID)
	s.mu.Lock()
	if s.ID == "" && result.SessionID != "" {
		s.ID = result.SessionID
	}
	if result.SessionID == "" && s.ID != "" {
		result.SessionID = s.ID
	}
	s.Events = append(s.Events, newEvents...)
	result.SessionEvents = append([]SessionEvent(nil), s.Events...)
	switch {
	case result.Cancelled || errors.Is(err, context.Canceled):
		result.Cancelled = true
		s.State = SessionCancelled
	case err != nil || result.ExitStatus != 0:
		s.State = SessionFailed
	default:
		s.State = SessionCompleted
	}
	if result.SessionState == "" {
		result.SessionState = s.State
	}
	s.mu.Unlock()
	return result, err
}

func (a *Adapter) execute(ctx context.Context, baseline, model, prompt, sessionID string) (Result, []SessionEvent, error) {
	capability, err := a.Probe(ctx)
	if err != nil {
		return Result{}, nil, err
	}
	args := []string{"opencode", "run", "--standalone", "--format", "json", "--model", model}
	if sessionID != "" {
		args = append(args, "--session", sessionID)
	}
	args = append(args, prompt)
	out, stderr, exit, runErr := a.command(ctx, args...)
	result := Result{BaselineCommit: baseline, ExecutableVersion: capability.Version, Output: out, ErrorOutput: stderr, ExitStatus: exit, Cancelled: ctx.Err() != nil}
	result.ChangedFiles = []string{}
	if changed, err := exec.Command("git", "-C", a.Workspace, "status", "--porcelain=v1", "-z").Output(); err == nil {
		result.ChangedFiles = parsePorcelainZ(changed)
	}
	if head, err := exec.Command("git", "-C", a.Workspace, "rev-parse", "HEAD").Output(); err == nil {
		result.HeadCommit = strings.TrimSpace(string(head))
	}
	events := parseSessionEvents(out)
	for _, event := range events {
		if event.SessionID != "" {
			result.SessionID = event.SessionID
			break
		}
	}
	result.SessionEvents = events
	result.Output = a.redact(result.Output)
	result.ErrorOutput = a.redact(result.ErrorOutput)
	for index := range events {
		events[index].Message = a.redact(events[index].Message)
	}
	for index := range result.SessionEvents {
		result.SessionEvents[index].Message = a.redact(result.SessionEvents[index].Message)
	}
	if runErr != nil && !result.Cancelled {
		return result, events, fmt.Errorf("OpenCode exit %d: %w", exit, a.redactError(runErr))
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		result.Cancelled = result.Cancelled || errors.Is(ctxErr, context.Canceled)
		return result, events, ctxErr
	}
	return result, events, nil
}

func (a *Adapter) redact(value string) string {
	for _, token := range a.redactionTokens {
		if token != "" {
			value = strings.ReplaceAll(value, token, "[REDACTED]")
		}
	}
	for _, valueToken := range a.AuthEnv {
		if len(valueToken) >= 16 {
			value = strings.ReplaceAll(value, valueToken, "[REDACTED]")
		}
	}
	return value
}

func (a *Adapter) redactError(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(a.redact(err.Error()))
}

func parseSessionEvents(output string) []SessionEvent {
	events := []SessionEvent{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var raw map[string]any
		if json.Unmarshal([]byte(line), &raw) != nil {
			continue
		}
		event := SessionEvent{}
		if value, ok := raw["type"].(string); ok {
			event.Type = value
		}
		event.SessionID = eventSessionID(raw)
		if event.Type == "error" {
			event.Message = eventErrorMessage(raw)
		}
		if event.Type == "" && event.SessionID == "" {
			continue
		}
		events = append(events, event)
	}
	return events
}

func eventSessionID(raw map[string]any) string {
	for _, key := range []string{"sessionID", "sessionId", "session_id"} {
		if value, ok := raw[key].(string); ok && value != "" {
			return value
		}
	}
	for _, nestedKey := range []string{"part", "properties"} {
		if nested, ok := raw[nestedKey].(map[string]any); ok {
			if value := eventSessionID(nested); value != "" {
				return value
			}
		}
	}
	return ""
}

func eventErrorMessage(raw map[string]any) string {
	if value, ok := raw["message"].(string); ok {
		return value
	}
	if errorValue, ok := raw["error"].(map[string]any); ok {
		if message, ok := errorValue["message"].(string); ok {
			return message
		}
		if kind, ok := errorValue["type"].(string); ok {
			return kind
		}
	}
	if value, ok := raw["error"].(string); ok {
		return value
	}
	return ""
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
