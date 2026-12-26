package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseSbxDiagnoseAuth(t *testing.T) {
	pass := []byte(`{"checks":[{"id":"authentication","name":"Authentication","status":"pass","message":"signed in"}]}`)
	if required, _ := parseSbxDiagnoseAuth(pass); required {
		t.Fatal("passing authentication reported as required")
	}
	fail := []byte(`{"checks":[{"id":"daemon","status":"pass"},{"id":"authentication","name":"Authentication","status":"fail","message":"not signed in","hint":"Run: sbx login"}]}`)
	required, message := parseSbxDiagnoseAuth(fail)
	if !required || !strings.Contains(message, "sbx login") {
		t.Fatalf("failing authentication = %v %q", required, message)
	}
	if required, _ := parseSbxDiagnoseAuth([]byte("not json")); required {
		t.Fatal("invalid diagnose json reported login required")
	}
}

func TestParseSbxLoginLineAndErrorDetection(t *testing.T) {
	url, code := parseSbxLoginLine("Your one-time device confirmation code is: ABCD-EFGH")
	if code != "ABCD-EFGH" || url != "" {
		t.Fatalf("code parse = %q %q", url, code)
	}
	url, code = parseSbxLoginLine("Open this URL to sign in: https://login.docker.com/activate?user_code=ABCD-EFGH")
	if !strings.Contains(url, "login.docker.com") || code != "" {
		t.Fatalf("url parse = %q %q", url, code)
	}
	if required, _ := loginRequiredFromError(errors.New("error: not signed in to Docker")); !required {
		t.Fatal("not signed in error not detected")
	}
	if required, _ := loginRequiredFromError(errors.New("exit status 1")); required {
		t.Fatal("unrelated error detected as login required")
	}
}

func TestWorkerReportsAndCompletesInteractiveSandboxLogin(t *testing.T) {
	const workerID = "11111111-1111-4111-8111-111111111111"
	var mu sync.Mutex
	healths := []map[string]any{}
	updates := []map[string]any{}
	pending := true
	authenticated := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+strings.Repeat("a", 64) {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/workers/"+workerID+"/health":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			healths = append(healths, body)
			_ = json.NewEncoder(w).Encode(body)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/workers/"+workerID+"/sandbox-login/pending":
			if pending {
				_ = json.NewEncoder(w).Encode(map[string]any{"login": map[string]any{"id": "login-1", "status": "requested"}})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"login": nil})
			}
		case r.Method == http.MethodPost && r.URL.Path == "/v1/workers/"+workerID+"/sandbox-login/login-1/update":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			updates = append(updates, body)
			if body["status"] == "authenticated" && pending {
				pending = false
				close(authenticated)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"login": map[string]any{"id": "login-1", "status": body["status"]}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var probeMu sync.Mutex
	probeRequired := true
	r := &workerRunner{
		cfg:                workerConfig{workerID: workerID, executionProfile: "docker-sandbox"},
		client:             client{base: server.URL, token: strings.Repeat("a", 64), http: server.Client()},
		healthInterval:     time.Hour,
		probeSandboxLogin:  func(context.Context) (bool, string) { probeMu.Lock(); defer probeMu.Unlock(); if probeRequired { return true, "sandbox requires Docker sign-in: run sbx login" }; return false, "" },
		runSandboxLogin: func(ctx context.Context, report func(status, loginURL, userCode, message string)) error {
			report("awaiting", "https://login.docker.com/activate?user_code=ABCD-EFGH", "ABCD-EFGH", "complete sign-in in your browser")
			return nil
		},
	}
	ctx := context.Background()
	r.maintainSandboxHealth(ctx, true)
	r.maintainSandboxLogin(ctx)
	select {
	case <-authenticated:
	case <-time.After(5 * time.Second):
		t.Fatal("interactive login did not complete")
	}
	// Wait for the background login goroutine to finish before forcing the cleared health report.
	deadline := time.Now().Add(2 * time.Second)
	for {
		r.loginMu.Lock()
		active := len(r.activeLogins)
		r.loginMu.Unlock()
		if active == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	probeMu.Lock()
	probeRequired = false
	probeMu.Unlock()
	r.maintainSandboxHealth(ctx, true)

	mu.Lock()
	defer mu.Unlock()
	if len(healths) < 2 || healths[0]["sandboxLoginRequired"] != true || healths[len(healths)-1]["sandboxLoginRequired"] != false {
		t.Fatalf("health reports = %v", healths)
	}
	seen := map[string]bool{}
	for _, update := range updates {
		status, _ := update["status"].(string)
		seen[status] = true
		if status == "awaiting" && (update["userCode"] != "ABCD-EFGH" || !strings.Contains(update["loginUrl"].(string), "login.docker.com")) {
			t.Fatalf("awaiting update = %v", update)
		}
	}
	if !seen["starting"] || !seen["awaiting"] || !seen["authenticated"] {
		t.Fatalf("login updates = %v", updates)
	}
}
