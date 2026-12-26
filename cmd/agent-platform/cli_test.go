package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/spanditime/agent-platform/internal/worker/isolation"
)

type fakeLauncher struct {
	mu        sync.Mutex
	launches  []isolation.Profile
	launchID  string
	launchErr error
	execCalls [][]string
	execOut   string
	execCode  int
	stopped   []string
	stopErr   error
}

func (f *fakeLauncher) Launch(ctx context.Context, profile isolation.Profile, workdir string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.launches = append(f.launches, profile)
	if f.launchErr != nil {
		return "", f.launchErr
	}
	return f.launchID, nil
}

func (f *fakeLauncher) Exec(ctx context.Context, sandboxID string, args []string) (string, string, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.execCalls = append(f.execCalls, append([]string{sandboxID}, args...))
	return f.execOut, "", f.execCode, nil
}

func (f *fakeLauncher) Stop(ctx context.Context, sandboxID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, sandboxID)
	return f.stopErr
}

func TestCLIConfigValidation(t *testing.T) {
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "manual-token")
	if err := os.WriteFile(tokenFile, []byte(strings.Repeat("a", 64)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AP_SERVER_URL", "http://127.0.0.1:8080")
	t.Setenv("AP_PROJECT_ID", "project-a")
	t.Setenv("AP_MANUAL_CREDENTIAL", "")
	t.Setenv("AP_MANUAL_CREDENTIAL_FILE", tokenFile)
	cfg, err := loadCLIConfig()
	if err != nil || cfg.ProjectID != "project-a" || len(cfg.Credential) != 64 {
		t.Fatalf("valid config rejected: %+v %v", cfg, err)
	}
	// Insecure non-loopback http server rejected.
	t.Setenv("AP_SERVER_URL", "http://example.invalid:8080")
	if _, err := loadCLIConfig(); err == nil {
		t.Fatal("non-loopback http server accepted")
	}
	// Group/world-readable credential file rejected.
	t.Setenv("AP_SERVER_URL", "http://127.0.0.1:8080")
	if err := os.Chmod(tokenFile, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCLIConfig(); err == nil {
		t.Fatal("insecure credential file accepted")
	}
	// Missing/invalid credential rejected.
	t.Setenv("AP_MANUAL_CREDENTIAL_FILE", "")
	t.Setenv("AP_MANUAL_CREDENTIAL", "short")
	if _, err := loadCLIConfig(); err == nil {
		t.Fatal("invalid credential accepted")
	}
}

func TestCLIManualCreateExecResumeStop(t *testing.T) {
	const token = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	var mu sync.Mutex
	var events []map[string]any
	var stopBodies []map[string]any
	var createBodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/projects/project-a/manual-sessions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			createBodies = append(createBodies, body)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"session": map[string]any{"id": "s1", "state": "created", "title": "t"},
				"profile": map[string]any{"backend": "docker-sandboxes", "kit": "kit:1", "writableAllowlist": []string{"workspace"}, "revision": "rev-1"},
				"grants":  map[string]any{"inferenceToken": "short-lived", "gitBranch": "manual/s1"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/manual-sessions/s1/events":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			events = append(events, body)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"recorded":true,"manualEvidenceOnly":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/manual-sessions/s1":
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "s1", "sandboxId": "sbx-1", "state": "running"}, "events": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/manual-sessions/s1/resume":
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "s1", "state": "resumed"}, "grants": map[string]any{"inferenceToken": "short-lived-2"}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/manual-sessions/s1/stop":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			stopBodies = append(stopBodies, body)
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "s1", "state": "terminated"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	launcher := &fakeLauncher{launchID: "sbx-1", execOut: "hello\n"}
	var stdout, stderr bytes.Buffer
	r := &runner{
		cfg:      cliConfig{ServerURL: server.URL, ProjectID: "project-a", Credential: token},
		client:   server.Client(),
		launcher: launcher,
		stdout:   &stdout,
		stderr:   &stderr,
		workdir:  t.TempDir(),
	}
	ctx := context.Background()
	if err := r.run(ctx, []string{"manual", "create", "--revision", strings.Repeat("b", 40), "--title", "spec work"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.Contains(stdout.String(), "sbx-1") || strings.Contains(stdout.String(), token) {
		t.Fatalf("create output = %s", stdout.String())
	}
	if len(launcher.launches) != 1 || launcher.launches[0].Revision != "rev-1" {
		t.Fatalf("launcher profiles = %+v", launcher.launches)
	}
	if len(events) != 1 || events[0]["sandboxId"] != "sbx-1" || events[0]["transition"] != "running" {
		t.Fatalf("events = %v", events)
	}
	if len(createBodies) != 1 || createBodies[0]["revision"] != strings.Repeat("b", 40) || createBodies[0]["title"] != "spec work" {
		t.Fatalf("create bodies = %v", createBodies)
	}
	if err := r.run(ctx, []string{"manual", "exec", "s1", "--", "echo", "hi"}); err != nil {
		t.Fatalf("exec: %v", err)
	}
	if stdout.String() == "" || !strings.Contains(stdout.String(), "hello") {
		t.Fatalf("exec output = %s", stdout.String())
	}
	if len(launcher.execCalls) != 1 || strings.Join(launcher.execCalls[0], " ") != "sbx-1 echo hi" {
		t.Fatalf("exec calls = %v", launcher.execCalls)
	}
	if err := r.run(ctx, []string{"manual", "resume", "s1"}); err != nil {
		t.Fatalf("resume: %v", err)
	}
	stdout.Reset()
	if err := r.run(ctx, []string{"manual", "stop", "s1"}); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if len(launcher.stopped) != 1 || launcher.stopped[0] != "sbx-1" {
		t.Fatalf("stopped = %v", launcher.stopped)
	}
	if len(stopBodies) != 1 || stopBodies[0]["cleanupStatus"] != "cleanup_ok" {
		t.Fatalf("stop bodies = %v", stopBodies)
	}
}

func TestCLICreateFailsClosedAndCleansUpWhenBackendUnavailable(t *testing.T) {
	const token = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	var stopBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/projects/project-a/manual-sessions":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"session": map[string]any{"id": "s1", "state": "created"},
				"profile": map[string]any{"backend": "docker-sandboxes", "revision": "rev-1"},
				"grants":  map[string]any{},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/manual-sessions/s1/stop":
			_ = json.NewDecoder(r.Body).Decode(&stopBody)
			_ = json.NewEncoder(w).Encode(map[string]any{"session": map[string]any{"id": "s1", "state": "terminated"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	launcher := &fakeLauncher{launchErr: isolation.ErrBackendUnavailable}
	r := &runner{
		cfg:      cliConfig{ServerURL: server.URL, ProjectID: "project-a", Credential: token},
		client:   server.Client(),
		launcher: launcher,
		stdout:   &bytes.Buffer{},
		stderr:   &bytes.Buffer{},
		workdir:  t.TempDir(),
	}
	err := r.run(context.Background(), []string{"manual", "create", "--revision", strings.Repeat("c", 40)})
	if err == nil || !strings.Contains(err.Error(), "failed closed") {
		t.Fatalf("expected fail-closed error, got %v", err)
	}
	if stopBody == nil || !strings.Contains(stopBody["cleanupStatus"].(string), "launch_failed") {
		t.Fatalf("failed launch did not report cleanup: %v", stopBody)
	}
}
