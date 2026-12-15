package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spanditime/agent-platform/internal/domain/agentpolicy"
)

func TestValidateClaim(t *testing.T) {
	base := claim{JobID: "job", AttemptID: "attempt", FencingToken: 1, BaselineCommit: strings.Repeat("a", 40), RepositoryURL: "/tmp/repo", ProviderID: "chatgpt", Model: "gpt-test", InferenceURL: "http://127.0.0.1:8080/v1/inference/attempt", InferenceToken: strings.Repeat("a", 64), RoleID: "developer", RoleRevision: 1, CapabilityRevision: 1, ProjectPolicyRevision: 1, AllowedPaths: []string{"cmd/**"}, ProtectedPaths: []string{"openspec/specs/**"}, Runtime: agentpolicy.Runtime{Kind: "opencode", Version: "2.4.1", IsolationProfile: "disposable-fixture"}}
	base.Definition.Scope = "Edit agent-result.txt"
	if err := validateClaim(base); err != nil {
		t.Fatalf("valid claim rejected: %v", err)
	}
	for name, mutate := range map[string]func(*claim){
		"model missing":       func(c *claim) { c.Model = "" },
		"grant missing":       func(c *claim) { c.InferenceToken = "" },
		"wrong attempt":       func(c *claim) { c.InferenceURL = "http://127.0.0.1:8080/v1/inference/other" },
		"remote inference":    func(c *claim) { c.InferenceURL = "https://example.invalid/v1/inference/attempt" },
		"scope missing":       func(c *claim) { c.Definition.Scope = "" },
		"role missing":        func(c *claim) { c.RoleID = "" },
		"profile unsupported": func(c *claim) { c.Runtime.IsolationProfile = "unconfined" },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := base
			mutate(&candidate)
			if err := validateClaim(candidate); err == nil {
				t.Fatal("incomplete or unsafe claim accepted")
			}
		})
	}
}

const testWorkerID = "44444444-4444-4444-8444-444444444444"

func writeWorkerTokenFile(t *testing.T, token string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "worker-token")
	if err := os.WriteFile(path, []byte(token+"\n"), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func newTestRunner(server *httptest.Server, token string) (*workerRunner, *[]time.Duration) {
	sleeps := []time.Duration{}
	runner := &workerRunner{
		cfg:       workerConfig{baseURL: server.URL, workerID: testWorkerID, tokenFile: "unused"},
		client:    client{base: server.URL, token: token, http: &http.Client{Timeout: time.Second}},
		baseDelay: time.Millisecond,
		maxDelay:  8 * time.Millisecond,
		randFloat: func() float64 { return 0.5 },
		sleep: func(ctx context.Context, delay time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
			sleeps = append(sleeps, delay)
			return nil
		},
	}
	return runner, &sleeps
}

func TestWorkerWaitsUntilActive(t *testing.T) {
	for _, initialState := range []string{"pending", "paused"} {
		t.Run(initialState, func(t *testing.T) {
			const token = "worker-token-test"
			var mu sync.Mutex
			state := initialState
			polls := 0
			requests := []string{}
			claimed := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer "+token {
					t.Errorf("missing worker bearer token")
				}
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/v1/workers/"+testWorkerID+"/register":
					var body struct {
						Capabilities map[string]string `json:"capabilities"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode registration: %v", err)
					}
					if body.Capabilities["runtime"] != "opencode" || body.Capabilities["profile"] != "disposable-fixture" || body.Capabilities["environment"] != "nix-flake" {
						t.Errorf("unexpected capabilities: %v", body.Capabilities)
					}
					requests = append(requests, "register")
					_ = json.NewEncoder(w).Encode(map[string]any{"id": testWorkerID, "state": state})
				case r.Method == http.MethodGet && r.URL.Path == "/v1/workers/"+testWorkerID+"/state":
					if claimed {
						t.Errorf("worker claimed before active state was observed")
					}
					polls++
					requests = append(requests, "state")
					if polls >= 2 {
						state = "active"
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"id": testWorkerID, "state": state})
				case r.Method == http.MethodPost && r.URL.Path == "/v1/workers/"+testWorkerID+"/claim":
					if state != "active" {
						t.Errorf("claim issued while worker state %s", state)
					}
					claimed = true
					requests = append(requests, "claim")
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			runner, sleeps := newTestRunner(server, token)
			if err := runner.run(context.Background()); err != nil {
				t.Fatalf("runner failed: %v", err)
			}
			if !claimed {
				t.Fatal("worker never claimed after activation")
			}
			if len(*sleeps) != 2 {
				t.Fatalf("expected two wait intervals while inactive, got %v", *sleeps)
			}
			if strings.Join(requests, ",") != "register,state,state,claim" {
				t.Fatalf("unexpected request order: %v", requests)
			}
			for _, delay := range *sleeps {
				if delay <= 0 || delay > runner.maxDelay {
					t.Fatalf("delay %s outside bound %s", delay, runner.maxDelay)
				}
			}
		})
	}
}

func TestWorkerStopsOnRevocation(t *testing.T) {
	for name, behavior := range map[string]func(int) (int, map[string]any){
		"register revoked": func(int) (int, map[string]any) {
			return http.StatusOK, map[string]any{"id": testWorkerID, "state": "revoked"}
		},
		"state revoked": func(call int) (int, map[string]any) {
			if call == 0 {
				return http.StatusOK, map[string]any{"id": testWorkerID, "state": "pending"}
			}
			return http.StatusOK, map[string]any{"id": testWorkerID, "state": "revoked"}
		},
		"credential rejected": func(call int) (int, map[string]any) {
			return http.StatusUnauthorized, map[string]any{"error": "unauthorized"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			const token = "revoked-token"
			var mu sync.Mutex
			registerCalls, claimCalls := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/register"):
					registerCalls++
					status, body := behavior(registerCalls - 1)
					if status >= 400 {
						w.WriteHeader(status)
					}
					_ = json.NewEncoder(w).Encode(body)
				case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/state"):
					status, body := behavior(registerCalls)
					if status >= 400 {
						w.WriteHeader(status)
					}
					_ = json.NewEncoder(w).Encode(body)
				case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/claim"):
					claimCalls++
					w.WriteHeader(http.StatusNoContent)
				}
			}))
			defer server.Close()
			runner, _ := newTestRunner(server, token)
			err := runner.run(context.Background())
			if !errors.Is(err, errWorkerRevoked) {
				t.Fatalf("expected revoked worker stop, got %v", err)
			}
			if claimCalls != 0 {
				t.Fatalf("revoked worker issued %d claim requests", claimCalls)
			}
		})
	}
}

func TestWorkerRetriesUnavailableControlPlane(t *testing.T) {
	const token = "retry-token"
	var mu sync.Mutex
	registerCalls, stateCalls, claimCalls := 0, 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/register"):
			registerCalls++
			if registerCalls == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"unavailable"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": testWorkerID, "state": "pending"})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/state"):
			stateCalls++
			if stateCalls == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"unavailable"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": testWorkerID, "state": "active"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/claim"):
			claimCalls++
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	runner, sleeps := newTestRunner(server, token)
	if err := runner.run(context.Background()); err != nil {
		t.Fatalf("runner failed after transient outages: %v", err)
	}
	if registerCalls != 2 || stateCalls != 2 || claimCalls != 1 {
		t.Fatalf("unexpected retry counts register=%d state=%d claim=%d", registerCalls, stateCalls, claimCalls)
	}
	if len(*sleeps) != 3 {
		t.Fatalf("expected three bounded backoff waits, got %v", *sleeps)
	}
	for _, delay := range *sleeps {
		if delay <= 0 || delay > runner.maxDelay {
			t.Fatalf("delay %s outside bound %s", delay, runner.maxDelay)
		}
	}
	if (*sleeps)[2] <= (*sleeps)[0] {
		t.Fatalf("backoff did not grow: %v", *sleeps)
	}
}

func TestWorkerBackoffBoundedWithJitter(t *testing.T) {
	runner := workerRunner{baseDelay: 100 * time.Millisecond, maxDelay: 400 * time.Millisecond, randFloat: func() float64 { return 0 }}
	want := []time.Duration{50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond, 200 * time.Millisecond, 200 * time.Millisecond}
	for i, expected := range want {
		if got := runner.delay(i + 1); got != expected {
			t.Fatalf("attempt %d delay = %s, want %s", i+1, got, expected)
		}
	}
	runner.randFloat = func() float64 { return 0.999 }
	for attempt := 1; attempt <= 10; attempt++ {
		got := runner.delay(attempt)
		if got <= 0 || got > runner.maxDelay || got < runner.baseDelay/2 {
			t.Fatalf("attempt %d delay %s outside bounded jitter range", attempt, got)
		}
	}
}

func TestReadWorkerTokenFile(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	valid := writeWorkerTokenFile(t, token, 0600)
	if got, err := readWorkerToken(valid); err != nil || got != token {
		t.Fatalf("valid token file rejected: %q %v", got, err)
	}
	permissive := writeWorkerTokenFile(t, token, 0644)
	if _, err := readWorkerToken(permissive); err == nil {
		t.Fatal("world-readable token file accepted")
	}
	invalid := writeWorkerTokenFile(t, "not-a-token", 0600)
	if _, err := readWorkerToken(invalid); err == nil {
		t.Fatal("short invalid token accepted")
	}
	missing := filepath.Join(t.TempDir(), "missing-token")
	if _, err := readWorkerToken(missing); err == nil {
		t.Fatal("missing token file accepted")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("worker created a missing token file")
	}
}

func TestLoadWorkerConfig(t *testing.T) {
	t.Setenv("AP_EXECUTION_PROFILE", "disposable-fixture")
	t.Setenv("AP_CONTROL_PLANE_URL", "http://127.0.0.1:8080")
	t.Setenv("AP_WORKER_ID", testWorkerID)
	t.Setenv("AP_WORKER_TOKEN_FILE", "/tmp/private-token")
	t.Setenv("AP_WORKER_CREDENTIAL_FILE", "")
	cfg, err := loadWorkerConfig()
	if err != nil || cfg.workerID != testWorkerID || cfg.tokenFile != "/tmp/private-token" {
		t.Fatalf("valid worker config rejected: %+v %v", cfg, err)
	}
	t.Setenv("AP_WORKER_ID", "not-a-uuid")
	if _, err := loadWorkerConfig(); err == nil {
		t.Fatal("non-UUID worker ID accepted")
	}
	t.Setenv("AP_WORKER_ID", testWorkerID)
	t.Setenv("AP_WORKER_TOKEN_FILE", "")
	if _, err := loadWorkerConfig(); err == nil {
		t.Fatal("missing token file configuration accepted")
	}
	t.Setenv("AP_WORKER_TOKEN_FILE", "/tmp/private-token")
	t.Setenv("AP_CONTROL_PLANE_URL", "https://remote.example.invalid")
	if _, err := loadWorkerConfig(); err == nil {
		t.Fatal("remote control-plane URL accepted in fixture profile")
	}
}
