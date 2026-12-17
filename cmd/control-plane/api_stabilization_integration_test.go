package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
)

func TestPostgresAPIAuthorizationValidationAndCredentialLifecycle(t *testing.T) {
	db, _ := openAdminTestDB(t)
	cfg := config.ControlPlane{
		ListenAddr:           "127.0.0.1:8080",
		AdminToken:           "legacy-admin-token",
		ChatGPTCredentialKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{11}, 32)),
	}
	app := newAPI(db, cfg)
	// Legacy admin token works for reads but never bypasses sensitive-route checks.
	if got := adminCall(t, app, http.MethodGet, "/v1/projects", nil, nil, ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated project list status %d", got.Code)
	}
	legacy := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, jsonBody(body))
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", "Bearer legacy-admin-token")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	if got := legacy(http.MethodGet, "/v1/projects", nil); got.Code != http.StatusOK {
		t.Fatalf("legacy admin read status %d: %s", got.Code, got.Body.String())
	}
	const password = "first-admin-password"
	cookie, csrf := bootstrapAdmin(t, app, "admin", password)

	projectBody := map[string]any{
		"id": "stable-project", "repositoryUrl": "https://example.invalid/fixture/repo",
		"credentialRef": "none", "stableBranch": "main", "sourceRevision": strings.Repeat("a", 40),
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/projects", projectBody, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("create project status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/projects", projectBody, cookie, csrf); got.Code != http.StatusConflict || decodeObject(t, got)["error"] != "project_exists" {
		t.Fatalf("duplicate project status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodGet, "/v1/projects/missing", nil, cookie, ""); got.Code != http.StatusNotFound {
		t.Fatalf("missing project status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodGet, "/v1/tasks/missing", nil, cookie, ""); got.Code != http.StatusNotFound {
		t.Fatalf("missing task status %d", got.Code)
	}

	// Malformed JSON, content types and state-changing CSRF/re-auth denials.
	for name, request := range map[string]*httptest.ResponseRecorder{
		"wrong content type": func() *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodPost, "/v1/projects", strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "text/plain")
			req.AddCookie(cookie)
			req.Header.Set("X-CSRF-Token", csrf)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			return rec
		}(),
		"unknown field": func() *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodPost, "/v1/projects", strings.NewReader(`{"unknown":true}`))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(cookie)
			req.Header.Set("X-CSRF-Token", csrf)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			return rec
		}(),
		"missing csrf": adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "p", "baseUrl": "https://api.example.invalid", "apiKey": "provider-secret-key"}, cookie, ""),
		"worker bearer token": func() *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodGet, "/v1/projects", nil)
			req.Header.Set("Authorization", "Bearer "+strings.Repeat("0", 64))
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			return rec
		}(),
	} {
		if request.Code != http.StatusBadRequest && request.Code != http.StatusForbidden && request.Code != http.StatusUnauthorized {
			t.Fatalf("%s status %d: %s", name, request.Code, request.Body.String())
		}
	}
	if _, err := db.Exec(context.Background(), `UPDATE admin_sessions SET last_reauth_at=now()-interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "stale-auth", "baseUrl": "https://api.example.invalid", "apiKey": "provider-secret-key"}, cookie, csrf); got.Code != http.StatusForbidden || decodeObject(t, got)["error"] != "reauthentication_required" {
		t.Fatalf("stale reauth status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/admin/reauth", map[string]string{"password": "wrong-password"}, cookie, csrf); got.Code != http.StatusUnauthorized {
		t.Fatalf("wrong reauth password status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/admin/reauth", map[string]string{"password": password}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("reauth status %d: %s", got.Code, got.Body.String())
	}

	// Provider/model/key validation and lifecycle.
	for name, body := range map[string]map[string]any{
		"invalid id":       {"id": "Bad_ID", "baseUrl": "https://api.example.invalid", "apiKey": "provider-secret-key", "enabled": true},
		"chatgpt reserved": {"id": "chatgpt", "baseUrl": "https://api.example.invalid", "apiKey": "provider-secret-key", "enabled": true},
		"invalid base url": {"id": "provider-one", "baseUrl": "http://api.example.invalid", "apiKey": "provider-secret-key", "enabled": true},
		"short api key":    {"id": "provider-one", "baseUrl": "https://api.example.invalid", "apiKey": "short", "enabled": true},
		"credential reuse": {"id": "provider-one", "baseUrl": "https://api.example.invalid", "apiKey": "legacy-admin-token", "enabled": true},
	} {
		if got := adminCall(t, app, http.MethodPost, "/v1/providers", body, cookie, csrf); got.Code != http.StatusBadRequest {
			t.Fatalf("%s provider status %d: %s", name, got.Code, got.Body.String())
		}
	}
	provider := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "provider-one", "baseUrl": "https://api.example.invalid", "apiKey": "provider-secret-key", "enabled": true}, cookie, csrf)
	if provider.Code != http.StatusCreated || strings.Contains(provider.Body.String(), "provider-secret-key") {
		t.Fatalf("provider create status %d: %s", provider.Code, provider.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "provider-one", "baseUrl": "https://api.example.invalid", "apiKey": "provider-secret-key", "enabled": true}, cookie, csrf); got.Code != http.StatusConflict {
		t.Fatalf("duplicate provider status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/providers/missing-provider", map[string]any{"baseUrl": "https://api.example.invalid", "enabled": false}, cookie, csrf); got.Code != http.StatusNotFound {
		t.Fatalf("missing provider update status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/providers/provider-one", map[string]any{"baseUrl": "https://api.example.invalid", "apiKey": "short", "enabled": false}, cookie, csrf); got.Code != http.StatusBadRequest {
		t.Fatalf("short rotated provider key status %d", got.Code)
	}
	updated := adminCall(t, app, http.MethodPut, "/v1/providers/provider-one", map[string]any{"baseUrl": "https://api.example.invalid/v2", "apiKey": "rotated-provider-key", "enabled": true}, cookie, csrf)
	if updated.Code != http.StatusOK || !strings.Contains(updated.Body.String(), `"revision":2`) || strings.Contains(updated.Body.String(), "rotated-provider-key") {
		t.Fatalf("provider update status %d: %s", updated.Code, updated.Body.String())
	}
	list := adminCall(t, app, http.MethodGet, "/v1/providers", nil, cookie, "")
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), "provider-secret-key") || strings.Contains(list.Body.String(), "rotated-provider-key") {
		t.Fatalf("provider list leaked or failed: %d %s", list.Code, list.Body.String())
	}
	for name, body := range map[string]map[string]any{
		"unknown capability": {"id": "model-one", "providerId": "provider-one", "modelSlug": "slug", "enabled": true, "capabilities": []string{"telepathy"}},
		"missing provider":   {"id": "model-one", "providerId": "missing-provider", "modelSlug": "slug", "enabled": true},
		"invalid slug":       {"id": "model-one", "providerId": "provider-one", "modelSlug": "bad slug", "enabled": true},
	} {
		if got := adminCall(t, app, http.MethodPost, "/v1/models", body, cookie, csrf); got.Code != http.StatusBadRequest {
			t.Fatalf("%s model status %d: %s", name, got.Code, got.Body.String())
		}
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/models", map[string]any{"id": "model-one", "providerId": "provider-one", "modelSlug": "slug", "enabled": true, "capabilities": []string{"coding"}}, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("model create status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/models", map[string]any{"id": "model-one", "providerId": "provider-one", "modelSlug": "slug", "enabled": true}, cookie, csrf); got.Code != http.StatusConflict {
		t.Fatalf("duplicate model status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/models/missing-model", map[string]any{"modelSlug": "slug", "enabled": true}, cookie, csrf); got.Code != http.StatusNotFound {
		t.Fatalf("missing model update status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/models/model-one", map[string]any{"modelSlug": "slug", "enabled": true, "capabilities": []string{"unknown"}}, cookie, csrf); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown capability update status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/missing/models/development", map[string]string{"modelId": "model-one"}, cookie, csrf); got.Code != http.StatusBadRequest {
		t.Fatalf("missing project mapping status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/stable-project/models/unknown", map[string]string{"modelId": "model-one"}, cookie, csrf); got.Code != http.StatusBadRequest {
		t.Fatalf("invalid workload mapping status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/stable-project/models/development", map[string]string{"modelId": "missing-model"}, cookie, csrf); got.Code != http.StatusBadRequest {
		t.Fatalf("missing model mapping status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/models/model-one", map[string]any{"modelSlug": "slug", "enabled": false}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("disable model status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/stable-project/models/development", map[string]string{"modelId": "model-one"}, cookie, csrf); got.Code != http.StatusBadRequest || decodeObject(t, got)["error"] != "model_unavailable" {
		t.Fatalf("disabled model mapping status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/models/model-one", map[string]any{"modelSlug": "slug", "enabled": true, "capabilities": []string{"coding", "tool-use"}}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("enable model status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/stable-project/models/development", map[string]string{"modelId": "model-one"}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("mapping status %d: %s", got.Code, got.Body.String())
	}

	// Secret lifecycle, redaction and malformed requests.
	secretPath := "/v1/projects/stable-project/secrets"
	for name, body := range map[string]map[string]any{
		"invalid name": {"name": "Bad Name", "value": "secret-value"},
		"empty value":  {"name": "valid-name", "value": ""},
		"bad env":      {"name": "valid-name", "environment": "Bad/Env", "value": "secret-value"},
	} {
		if got := adminCall(t, app, http.MethodPost, secretPath, body, cookie, csrf); got.Code != http.StatusBadRequest {
			t.Fatalf("%s secret status %d: %s", name, got.Code, got.Body.String())
		}
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/projects/missing/secrets", map[string]any{"name": "valid-name", "value": "secret-value"}, cookie, csrf); got.Code != http.StatusNotFound {
		t.Fatalf("secret missing project status %d", got.Code)
	}
	createdSecret := adminCall(t, app, http.MethodPost, secretPath, map[string]any{"name": "valid-name", "value": "secret-value"}, cookie, csrf)
	if createdSecret.Code != http.StatusCreated || strings.Contains(createdSecret.Body.String(), "secret-value") {
		t.Fatalf("secret create status %d: %s", createdSecret.Code, createdSecret.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, secretPath, map[string]any{"name": "valid-name", "value": "secret-value"}, cookie, csrf); got.Code != http.StatusConflict {
		t.Fatalf("duplicate secret status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodGet, secretPath+"/valid-name", nil, cookie, ""); got.Code != http.StatusOK || strings.Contains(got.Body.String(), "secret-value") || !strings.Contains(got.Body.String(), `"latestVersion":1`) {
		t.Fatalf("secret detail status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodGet, secretPath+"/missing-name", nil, cookie, ""); got.Code != http.StatusNotFound {
		t.Fatalf("missing secret status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPost, secretPath+"/valid-name/rotate", map[string]any{"value": ""}, cookie, csrf); got.Code != http.StatusBadRequest {
		t.Fatalf("empty secret rotation status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPost, secretPath+"/valid-name/rotate", map[string]any{"value": "rotated-value"}, cookie, csrf); got.Code != http.StatusOK || strings.Contains(got.Body.String(), "rotated-value") {
		t.Fatalf("secret rotation status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, secretPath+"/valid-name/revoke", map[string]any{"version": 99}, cookie, csrf); got.Code != http.StatusNotFound {
		t.Fatalf("missing secret version revoke status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPost, secretPath+"/valid-name/revoke", map[string]any{}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("secret revoke status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPost, secretPath+"/valid-name/rotate", map[string]any{"value": "after-revoke"}, cookie, csrf); got.Code != http.StatusConflict || decodeObject(t, got)["error"] != "secret_disabled" {
		t.Fatalf("rotate disabled secret status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodGet, "/v1/projects/missing/secret-references", nil, cookie, ""); got.Code != http.StatusNotFound {
		t.Fatalf("secret references missing project status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodGet, "/v1/projects/missing/secret-grants", nil, cookie, ""); got.Code != http.StatusNotFound {
		t.Fatalf("secret grants missing project status %d", got.Code)
	}

	// Bot scope/branch validation and lifecycle metadata redaction.
	for name, body := range map[string]map[string]any{
		"invalid project": {"projectId": "missing-project", "forgejoUser": "project-bot", "forgejoToken": "forgejo-token-value", "scopes": []string{"request:create"}},
		"invalid scope":   {"projectId": "stable-project", "forgejoUser": "project-bot", "forgejoToken": "forgejo-token-value", "scopes": []string{"admin:all"}},
		"invalid pattern": {"projectId": "stable-project", "forgejoUser": "project-bot", "forgejoToken": "forgejo-token-value", "scopes": []string{"request:create"}, "branchPattern": "main/*/x"},
		"stable pattern":  {"projectId": "stable-project", "forgejoUser": "project-bot", "forgejoToken": "forgejo-token-value", "scopes": []string{"request:create"}, "branchPattern": "main*"},
		"short token":     {"projectId": "stable-project", "forgejoUser": "project-bot", "forgejoToken": "short", "scopes": []string{"request:create"}},
		"past expiration": {"projectId": "stable-project", "forgejoUser": "project-bot", "forgejoToken": "forgejo-token-value", "scopes": []string{"request:create"}, "expiresAt": "2020-01-01T00:00:00Z"},
	} {
		if got := adminCall(t, app, http.MethodPost, "/v1/bots", body, cookie, csrf); got.Code != http.StatusBadRequest {
			t.Fatalf("%s bot status %d: %s", name, got.Code, got.Body.String())
		}
	}
	botCreated := adminCall(t, app, http.MethodPost, "/v1/bots", map[string]any{
		"id": "bot-one", "projectId": "stable-project", "forgejoUser": "project-bot",
		"forgejoToken": "forgejo-token-value", "scopes": []string{"request:create"},
	}, cookie, csrf)
	if botCreated.Code != http.StatusCreated || strings.Contains(botCreated.Body.String(), "forgejo-token-value") {
		t.Fatalf("bot create status %d: %s", botCreated.Code, botCreated.Body.String())
	}
	botBody := decodeObject(t, botCreated)
	botKey, _ := botBody["apiKey"].(string)
	if len(botKey) != 64 {
		t.Fatalf("bot api key missing: %s", botCreated.Body.String())
	}
	if got := adminCall(t, app, http.MethodGet, "/v1/bots/bot-one", nil, cookie, ""); got.Code != http.StatusOK || strings.Contains(got.Body.String(), "forgejo-token-value") || strings.Contains(got.Body.String(), botKey) {
		t.Fatalf("bot metadata leaked: %d %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodGet, "/v1/bots/missing", nil, cookie, ""); got.Code != http.StatusNotFound {
		t.Fatalf("missing bot status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/bots/bot-one/rotate", map[string]any{}, cookie, csrf); got.Code != http.StatusOK || strings.Contains(got.Body.String(), "forgejo-token-value") {
		t.Fatalf("bot rotate status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/bots/missing/rotate", map[string]any{}, cookie, csrf); got.Code != http.StatusNotFound {
		t.Fatalf("missing bot rotate status %d", got.Code)
	}
	botCall := func(method, path, token string, body any) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, jsonBody(body))
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	if got := botCall(http.MethodPost, "/v1/projects/stable-project/bot/requests", botKey, map[string]any{"title": "request"}); got.Code != http.StatusUnauthorized {
		t.Fatalf("rotated-out bot key status %d", got.Code)
	}
	rotated := adminCall(t, app, http.MethodPost, "/v1/bots/bot-one/rotate", map[string]any{}, cookie, csrf)
	if rotated.Code != http.StatusOK {
		t.Fatalf("second bot rotate status %d", rotated.Code)
	}
	newBotKey, _ := decodeObject(t, rotated)["apiKey"].(string)
	if got := botCall(http.MethodPost, "/v1/projects/missing-project/bot/requests", newBotKey, map[string]any{"title": "request"}); got.Code != http.StatusForbidden || decodeObject(t, got)["error"] != "wrong_project" {
		t.Fatalf("wrong project bot status %d: %s", got.Code, got.Body.String())
	}
	if got := botCall(http.MethodPost, "/v1/projects/stable-project/bot/push-grants", newBotKey, map[string]any{"branch": "bot/feature"}); got.Code != http.StatusForbidden || decodeObject(t, got)["error"] != "insufficient_scope" {
		t.Fatalf("insufficient scope bot status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/bots/bot-one/revoke", map[string]any{}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("bot revoke status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/bots/bot-one/rotate", map[string]any{}, cookie, csrf); got.Code != http.StatusConflict || decodeObject(t, got)["error"] != "bot_revoked" {
		t.Fatalf("rotate revoked bot status %d: %s", got.Code, got.Body.String())
	}
	if got := botCall(http.MethodPost, "/v1/projects/stable-project/bot/requests", newBotKey, map[string]any{"title": "request"}); got.Code != http.StatusUnauthorized {
		t.Fatalf("revoked bot key status %d", got.Code)
	}

	// Queue/console/asset negative and restart-recovery checks.
	for name, request := range map[string]struct {
		method, path string
		body         any
		code         int
	}{
		"scan missing project":    {http.MethodPost, "/v1/projects/missing/scan", nil, http.StatusNotFound},
		"scan invalid revision":   {http.MethodPost, "/v1/projects/stable-project/scan", map[string]string{"revision": "not-a-revision"}, http.StatusBadRequest},
		"scan invalid json":       {http.MethodPost, "/v1/projects/stable-project/scan", "not-an-object", http.StatusBadRequest},
		"queue missing project":   {http.MethodGet, "/v1/projects/missing/queue", nil, http.StatusNotFound},
		"resolve missing blocker": {http.MethodPost, "/v1/projects/stable-project/blockers/missing/resolve", map[string]string{"resolution": "note"}, http.StatusNotFound},
	} {
		if got := adminCall(t, app, request.method, request.path, request.body, cookie, csrf); got.Code != request.code {
			t.Fatalf("%s status %d: %s", name, got.Code, got.Body.String())
		}
	}
	for _, path := range []string{"/console", "/assets/console.js"} {
		got := adminCall(t, app, http.MethodGet, path, nil, nil, "")
		if got.Code != http.StatusOK || !strings.Contains(got.Header().Get("Content-Security-Policy"), "default-src 'none'") || got.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("console asset %s status %d headers %v", path, got.Code, got.Header())
		}
	}
	if got := adminCall(t, app, http.MethodGet, "/v1/unknown", nil, cookie, ""); got.Code != http.StatusNotImplemented {
		t.Fatalf("unimplemented route status %d", got.Code)
	}

	// A fresh pool/handler using the same database and session cookie recovers state.
	reopened, err := pgxpool.New(context.Background(), apiTestDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	restarted := newAPI(reopened, cfg)
	recovered := adminCall(t, restarted, http.MethodGet, "/v1/projects/stable-project", nil, cookie, "")
	if recovered.Code != http.StatusOK || !strings.Contains(recovered.Body.String(), `"id":"stable-project"`) {
		t.Fatalf("restart recovery status %d: %s", recovered.Code, recovered.Body.String())
	}
	secretsAfterRestart := adminCall(t, restarted, http.MethodGet, secretPath+"/valid-name", nil, cookie, "")
	if secretsAfterRestart.Code != http.StatusOK || !strings.Contains(secretsAfterRestart.Body.String(), `"state":"disabled"`) || strings.Contains(secretsAfterRestart.Body.String(), "rotated-value") {
		t.Fatalf("secret restart state %d: %s", secretsAfterRestart.Code, secretsAfterRestart.Body.String())
	}
	var auditCount int
	if err := reopened.QueryRow(context.Background(), `SELECT count(*) FROM admin_audit`).Scan(&auditCount); err != nil || auditCount == 0 {
		t.Fatalf("audit records after mutations = %d, %v", auditCount, err)
	}
}

func apiTestDatabaseURL(t *testing.T) string {
	t.Helper()
	value := os.Getenv("AP_TEST_DATABASE_URL")
	if value == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	return value
}
