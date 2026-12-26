package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestPostgresWorkerSandboxLoginNotificationAndInteractiveFlow(t *testing.T) {
	db, _ := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	app := newAPIWithQueueSource(db, cfg, nil)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key = %d %s", rec.Code, rec.Body.String())
	}
	const revision = "1111111111111111111111111111111111111111"
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody("sandbox-login-proj", "https://example.invalid/fixture/proj", revision), cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create project = %d %s", rec.Code, rec.Body.String())
	}
	configureQueueModel(t, app, cookie, csrf, "sandbox-login-proj", "sandbox-login-model", []string{"coding", "tool-use", "structured-output"})

	createWorker := func() (string, string) {
		rec := adminCall(t, app, http.MethodPost, "/v1/workers", map[string]string{}, cookie, csrf)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create worker = %d %s", rec.Code, rec.Body.String())
		}
		body := decodeObject(t, rec)
		id := body["id"].(string)
		token := body["workerToken"].(string)
		register := workerCall(t, app, http.MethodPost, "/v1/workers/"+id+"/register", token, map[string]any{"capabilities": map[string]string{"runtime": "opencode", "profile": "docker-sandbox", "environment": "nix-flake"}})
		if register.Code != http.StatusOK {
			t.Fatalf("register worker = %d %s", register.Code, register.Body.String())
		}
		if rec := adminCall(t, app, http.MethodPost, "/v1/workers/"+id+"/active", map[string]string{}, cookie, csrf); rec.Code != http.StatusOK {
			t.Fatalf("activate worker = %d %s", rec.Code, rec.Body.String())
		}
		return id, token
	}
	workerID, workerToken := createWorker()
	_, otherToken := createWorker()

	// Worker reports that the host sandbox daemon requires Docker sign-in.
	health := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/health", workerToken, map[string]any{"sandboxLoginRequired": true, "message": "sandbox requires Docker sign-in: run sbx login"})
	if health.Code != http.StatusOK || decodeObject(t, health)["sandboxLoginRequired"] != true {
		t.Fatalf("worker health = %d %s", health.Code, health.Body.String())
	}
	if rec := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/health", otherToken, map[string]any{"sandboxLoginRequired": true}); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-worker health = %d", rec.Code)
	}
	if rec := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/health", workerToken, map[string]any{"sandboxLoginRequired": true, "message": strings.Repeat("x", 600)}); rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized health message = %d", rec.Code)
	}
	workerView := adminCall(t, app, http.MethodGet, "/v1/workers/"+workerID, nil, cookie, "")
	if workerView.Code != http.StatusOK || decodeObject(t, workerView)["sandboxLoginRequired"] != true {
		t.Fatalf("worker view = %d %s", workerView.Code, workerView.Body.String())
	}

	// The web UI setup checklist notifies the operator that sbx login is required.
	steps, _, _ := stepStatuses(t, adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["sandbox-login"]["status"] != "action_required" || !strings.Contains(steps["sandbox-login"]["detail"].(string), "sbx login") {
		t.Fatalf("sandbox-login setup step = %v", steps["sandbox-login"])
	}

	// Operator starts the interactive device-code login from the console/API.
	started := adminCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/sandbox-login", map[string]string{}, cookie, csrf)
	if started.Code != http.StatusCreated {
		t.Fatalf("start sandbox login = %d %s", started.Code, started.Body.String())
	}
	loginID := decodeObject(t, started)["login"].(map[string]any)["id"].(string)

	// Worker polls the pending login; a different worker cannot touch it.
	if rec := workerCall(t, app, http.MethodGet, "/v1/workers/"+workerID+"/sandbox-login/pending", otherToken, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-worker pending = %d", rec.Code)
	}
	pending := workerCall(t, app, http.MethodGet, "/v1/workers/"+workerID+"/sandbox-login/pending", workerToken, nil)
	if pending.Code != http.StatusOK || decodeObject(t, pending)["login"].(map[string]any)["id"] != loginID {
		t.Fatalf("pending login = %d %s", pending.Code, pending.Body.String())
	}
	if rec := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/sandbox-login/"+loginID+"/update", otherToken, map[string]any{"status": "starting"}); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-worker login update = %d", rec.Code)
	}
	starting := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/sandbox-login/"+loginID+"/update", workerToken, map[string]any{"status": "starting", "message": "running sbx login"})
	if starting.Code != http.StatusOK {
		t.Fatalf("starting update = %d %s", starting.Code, starting.Body.String())
	}
	awaiting := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/sandbox-login/"+loginID+"/update", workerToken, map[string]any{"status": "awaiting", "loginUrl": "https://login.docker.com/activate?user_code=ABCD-EFGH", "userCode": "ABCD-EFGH", "message": "complete sign-in in your browser"})
	if awaiting.Code != http.StatusOK {
		t.Fatalf("awaiting update = %d %s", awaiting.Code, awaiting.Body.String())
	}
	status := adminCall(t, app, http.MethodGet, "/v1/workers/"+workerID+"/sandbox-login", nil, cookie, "")
	if status.Code != http.StatusOK {
		t.Fatalf("get sandbox login = %d %s", status.Code, status.Body.String())
	}
	statusBody := decodeObject(t, status)
	login := statusBody["login"].(map[string]any)
	if login["status"] != "awaiting" || login["userCode"] != "ABCD-EFGH" || !strings.Contains(login["loginUrl"].(string), "login.docker.com") {
		t.Fatalf("awaiting login view = %v", login)
	}
	steps, _, _ = stepStatuses(t, adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if !strings.Contains(steps["sandbox-login"]["detail"].(string), "ABCD-EFGH") {
		t.Fatalf("setup status did not surface login device code: %v", steps["sandbox-login"])
	}

	// Login completes: worker health clears and setup step becomes complete.
	completed := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/sandbox-login/"+loginID+"/update", workerToken, map[string]any{"status": "authenticated", "message": "sbx login completed"})
	if completed.Code != http.StatusOK {
		t.Fatalf("authenticated update = %d %s", completed.Code, completed.Body.String())
	}
	workerView = adminCall(t, app, http.MethodGet, "/v1/workers/"+workerID, nil, cookie, "")
	if workerView.Code != http.StatusOK || decodeObject(t, workerView)["sandboxLoginRequired"] != false {
		t.Fatalf("worker view after login = %d %s", workerView.Code, workerView.Body.String())
	}
	status = adminCall(t, app, http.MethodGet, "/v1/workers/"+workerID+"/sandbox-login", nil, cookie, "")
	if decodeObject(t, status)["login"].(map[string]any)["status"] != "authenticated" {
		t.Fatalf("completed login view = %s", status.Body.String())
	}
	steps, _, _ = stepStatuses(t, adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["sandbox-login"]["status"] != "complete" {
		t.Fatalf("sandbox-login step after completion = %v", steps["sandbox-login"])
	}
	if rec := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/sandbox-login/"+loginID+"/update", workerToken, map[string]any{"status": "failed"}); rec.Code != http.StatusConflict {
		t.Fatalf("update terminal login = %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/sandbox-login", map[string]string{}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("restart sandbox login = %d %s", rec.Code, rec.Body.String())
	}
	page := adminCall(t, app, http.MethodGet, "/console", nil, cookie, "")
	script := adminCall(t, app, http.MethodGet, "/assets/console.js", nil, cookie, "")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "start-sandbox-login") || !strings.Contains(page.Body.String(), "Worker sandbox login") || script.Code != http.StatusOK || !strings.Contains(script.Body.String(), "pollSandboxLogin") {
		t.Fatalf("console sandbox login UI missing: page=%d script=%d", page.Code, script.Code)
	}
}
