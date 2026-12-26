package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
)

const testWorkerUUID = "33333333-3333-4333-8333-333333333333"

func openAdminTestDB(t *testing.T) (*pgxpool.Pool, context.Context) {
	t.Helper()
	databaseURL := os.Getenv("AP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	db, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	ctx := context.Background()
	resetAdminTestTables(t, db)
	t.Cleanup(func() { resetAdminTestTables(t, db) })
	return db, ctx
}

func resetAdminTestTables(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	_, err := db.Exec(context.Background(), `TRUNCATE TABLE admin_audit,admin_sessions,admin_users,bootstrap_state,event_inbox,event_outbox,approvals,validation_runs,pull_request_links,leases,attempts,jobs,task_definitions,project_model_mappings,model_catalog,chatgpt_connections,api_providers,workers,projects,secret_audit,secret_grants,secret_versions,secrets,secret_scopes,bot_audit,bot_git_grants,bot_api_keys,bot_forgejo_credentials,project_bots,project_scans,project_changes,project_tasks,project_blockers,delivery_queue,scheduling_policies,project_dispatch_state,manual_credentials,project_manual_connections,manual_sessions,manual_session_events,manual_audit,worker_sandbox_logins RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("reset tables: %v", err)
	}
}

func jsonBody(body any) *bytes.Reader {
	if body == nil {
		return bytes.NewReader(nil)
	}
	data, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return bytes.NewReader(data)
}

func adminCall(t *testing.T, app http.Handler, method, path string, body any, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, jsonBody(body))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if method != http.MethodGet && csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func responseCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == adminSessionCookie {
			return cookie
		}
	}
	return nil
}

func decodeObject(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return value
}

func bootstrapAdmin(t *testing.T, app http.Handler, username, password string) (*http.Cookie, string) {
	t.Helper()
	rec := adminCall(t, app, http.MethodPost, "/v1/bootstrap", map[string]string{"username": username, "password": password}, nil, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("bootstrap status %d: %s", rec.Code, rec.Body.String())
	}
	cookie := responseCookie(rec)
	if cookie == nil || cookie.Value == "" {
		t.Fatal("bootstrap did not set session cookie")
	}
	body := decodeObject(t, rec)
	csrf, _ := body["csrfToken"].(string)
	if csrf == "" {
		t.Fatal("bootstrap did not return csrf token")
	}
	return cookie, csrf
}

func privateKeyConfig(t *testing.T) (config.ControlPlane, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "chatgpt-credential.key")
	cfg := config.ControlPlane{ListenAddr: "127.0.0.1:8080", ChatGPTKeyFile: path}
	return cfg, path
}

func stepStatuses(t *testing.T, rec *httptest.ResponseRecorder) (map[string]map[string]any, string, bool) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("setup status %d: %s", rec.Code, rec.Body.String())
	}
	body := decodeObject(t, rec)
	steps := map[string]map[string]any{}
	for _, raw := range body["steps"].([]any) {
		item := raw.(map[string]any)
		steps[item["id"].(string)] = item
	}
	next, _ := body["nextStep"].(string)
	complete, _ := body["complete"].(bool)
	return steps, next, complete
}

func TestPostgresAdminConsoleBootstrapAndSessions(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	_ = ctx
	cfg, _ := privateKeyConfig(t)
	app := newAPI(db, cfg)

	status := adminCall(t, app, http.MethodGet, "/v1/bootstrap/status", nil, nil, "")
	if status.Code != 200 || decodeObject(t, status)["setupRequired"] != true || decodeObject(t, status)["loopback"] != true {
		t.Fatalf("unexpected bootstrap status %d: %s", status.Code, status.Body.String())
	}
	if rec := adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated setup status %d", rec.Code)
	}
	const password = "first-admin-password"
	rec := adminCall(t, app, http.MethodPost, "/v1/bootstrap", map[string]string{"username": "admin", "password": password}, nil, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("bootstrap status %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), password) {
		t.Fatal("bootstrap response exposed password")
	}
	cookie := responseCookie(rec)
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Secure || cookie.Path != "/" {
		t.Fatalf("unexpected session cookie attributes: %+v", cookie)
	}
	csrf := decodeObject(t, rec)["csrfToken"].(string)
	var users int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM admin_users`).Scan(&users); err != nil || users != 1 {
		t.Fatalf("admin count %d err %v", users, err)
	}
	var method string
	if err := db.QueryRow(context.Background(), `SELECT provisioning_method FROM bootstrap_state WHERE id=1`).Scan(&method); err != nil || method != "interactive" {
		t.Fatalf("bootstrap state %q err %v", method, err)
	}
	replay := adminCall(t, app, http.MethodPost, "/v1/bootstrap", map[string]string{"username": "second", "password": "second-admin-password"}, nil, "")
	if replay.Code != http.StatusConflict || decodeObject(t, replay)["error"] != "administrator_exists" {
		t.Fatalf("bootstrap replay status %d: %s", replay.Code, replay.Body.String())
	}
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM admin_users`).Scan(&users); err != nil || users != 1 {
		t.Fatalf("replay created another admin: %d %v", users, err)
	}
	if status := adminCall(t, app, http.MethodGet, "/v1/bootstrap/status", nil, nil, ""); decodeObject(t, status)["setupRequired"] != false {
		t.Fatal("setup remained enabled after administrator creation")
	}

	session := adminCall(t, app, http.MethodGet, "/v1/admin/session", nil, cookie, "")
	if session.Code != 200 || decodeObject(t, session)["authenticated"] != true || decodeObject(t, session)["csrfToken"] != csrf {
		t.Fatalf("session status %d: %s", session.Code, session.Body.String())
	}
	if strings.Contains(session.Body.String(), password) || strings.Contains(session.Body.String(), cookie.Value) {
		t.Fatal("session status leaked credential")
	}
	project := map[string]string{"id": "session-project", "repositoryUrl": "https://example.invalid/repo", "credentialRef": "none", "stableBranch": "main", "sourceRevision": strings.Repeat("a", 40)}
	if got := adminCall(t, app, http.MethodPost, "/v1/projects", project, cookie, ""); got.Code != http.StatusForbidden || decodeObject(t, got)["error"] != "csrf_required" {
		t.Fatalf("missing csrf status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/projects", project, cookie, "wrong-csrf"); got.Code != http.StatusForbidden {
		t.Fatalf("wrong csrf status %d", got.Code)
	}
	var projects int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM projects`).Scan(&projects); err != nil || projects != 0 {
		t.Fatalf("csrf failure changed state: %d %v", projects, err)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/projects", project, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("session mutation status %d: %s", got.Code, got.Body.String())
	}

	if _, err := db.Exec(context.Background(), `UPDATE admin_sessions SET expires_at=now()-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if got := adminCall(t, app, http.MethodGet, "/v1/projects", nil, cookie, ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("expired session status %d", got.Code)
	}
	signIn := adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "admin", "password": password}, nil, "")
	if signIn.Code != 200 {
		t.Fatalf("sign in status %d: %s", signIn.Code, signIn.Body.String())
	}
	cookie2 := responseCookie(signIn)
	csrf2 := decodeObject(t, signIn)["csrfToken"].(string)
	if _, err := db.Exec(context.Background(), `UPDATE admin_sessions SET revoked_at=now() WHERE revoked_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	if got := adminCall(t, app, http.MethodGet, "/v1/projects", nil, cookie2, ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session status %d", got.Code)
	}
	signIn = adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "admin", "password": password}, nil, "")
	cookie3 := responseCookie(signIn)
	csrf3 := decodeObject(t, signIn)["csrfToken"].(string)
	if got := adminCall(t, app, http.MethodPost, "/v1/admin/sign-out", map[string]string{}, cookie3, ""); got.Code != http.StatusForbidden {
		t.Fatalf("sign-out without csrf status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/admin/sign-out", map[string]string{}, cookie3, csrf3); got.Code != 200 {
		t.Fatalf("sign-out status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodGet, "/v1/projects", nil, cookie3, ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out session status %d", got.Code)
	}
	_ = csrf2

	tlsReq := httptest.NewRequest(http.MethodPost, "/v1/admin/sign-in", jsonBody(map[string]string{"username": "admin", "password": password}))
	tlsReq.Header.Set("Content-Type", "application/json")
	tlsReq.TLS = &tls.ConnectionState{}
	tlsRec := httptest.NewRecorder()
	app.ServeHTTP(tlsRec, tlsReq)
	if tlsRec.Code != 200 || responseCookie(tlsRec) == nil || !responseCookie(tlsRec).Secure {
		t.Fatalf("secure cookie over TLS failed: %d cookie=%+v", tlsRec.Code, responseCookie(tlsRec))
	}
}

func TestPostgresAdminBootstrapProofs(t *testing.T) {
	db, _ := openAdminTestDB(t)
	cfg := config.ControlPlane{ListenAddr: "0.0.0.0:8080", BootstrapSecret: "one-time-bootstrap-secret"}
	app := newAPI(db, cfg)
	status := adminCall(t, app, http.MethodGet, "/v1/bootstrap/status", nil, nil, "")
	body := decodeObject(t, status)
	if status.Code != 200 || body["setupRequired"] != true || body["loopback"] != false || body["bootstrapSecretRequired"] != true {
		t.Fatalf("unexpected remote bootstrap status: %s", status.Body.String())
	}
	for _, secret := range []string{"", "wrong-secret"} {
		rec := adminCall(t, app, http.MethodPost, "/v1/bootstrap", map[string]string{"username": "admin", "password": "remote-admin-password", "bootstrapSecret": secret}, nil, "")
		if rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "invalid_bootstrap_secret" {
			t.Fatalf("remote bootstrap without proof status %d: %s", rec.Code, rec.Body.String())
		}
	}
	var admins int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM admin_users`).Scan(&admins); err != nil || admins != 0 {
		t.Fatalf("rejected remote bootstrap created admin: %d %v", admins, err)
	}
	rec := adminCall(t, app, http.MethodPost, "/v1/bootstrap", map[string]string{"username": "admin", "password": "remote-admin-password", "bootstrapSecret": "one-time-bootstrap-secret"}, nil, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("remote bootstrap with secret status %d: %s", rec.Code, rec.Body.String())
	}
	replay := adminCall(t, app, http.MethodPost, "/v1/bootstrap", map[string]string{"username": "admin2", "password": "remote-admin-password", "bootstrapSecret": "one-time-bootstrap-secret"}, nil, "")
	if replay.Code != http.StatusConflict {
		t.Fatalf("remote bootstrap replay status %d: %s", replay.Code, replay.Body.String())
	}
}

func TestPostgresAdminProvisioningAndRecovery(t *testing.T) {
	db, ctx := openAdminTestDB(t)

	cfg := config.ControlPlane{ListenAddr: "127.0.0.1:8080", AdminUser: "root", AdminPassword: "root-password-123"}
	var output bytes.Buffer
	created, err := provisionDefaultAdministrator(ctx, db, cfg, &output)
	if err != nil || !created || output.Len() != 0 {
		t.Fatalf("provision failed: created=%v out=%q err=%v", created, output.String(), err)
	}
	var stored string
	if err := db.QueryRow(ctx, `SELECT password_hash FROM admin_users WHERE username='root'`).Scan(&stored); err != nil || !strings.HasPrefix(stored, "argon2id$") || strings.Contains(stored, "root-password-123") {
		t.Fatalf("unsafe password hash: %q %v", stored, err)
	}
	var method string
	if err := db.QueryRow(ctx, `SELECT provisioning_method FROM bootstrap_state WHERE id=1`).Scan(&method); err != nil || method != "environment" {
		t.Fatalf("provisioning method %q %v", method, err)
	}
	output.Reset()
	created, err = provisionDefaultAdministrator(ctx, db, config.ControlPlane{ListenAddr: "127.0.0.1:8080", AdminUser: "root", AdminPassword: "other-password-456"}, &output)
	if err != nil || created || output.Len() != 0 {
		t.Fatalf("second provision changed state: created=%v out=%q err=%v", created, output.String(), err)
	}
	app := newAPI(db, config.ControlPlane{ListenAddr: "127.0.0.1:8080"})
	if rec := adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "root", "password": "root-password-123"}, nil, ""); rec.Code != 200 {
		t.Fatalf("original password rejected after second provision: %d", rec.Code)
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "root", "password": "other-password-456"}, nil, ""); rec.Code != 401 {
		t.Fatalf("existing administrator overwritten: %d", rec.Code)
	}

	resetAdminTestTables(t, db)
	output.Reset()
	generatedCfg := config.ControlPlane{ListenAddr: "127.0.0.1:8080", AdminUser: "root"}
	created, err = provisionDefaultAdministrator(ctx, db, generatedCfg, &output)
	if err != nil || !created {
		t.Fatalf("generated provision failed: %v %v", created, err)
	}
	text := output.String()
	marker := "Generated administrator password for root (shown once): "
	if !strings.HasPrefix(text, marker) || strings.Count(text, "\n") != 1 {
		t.Fatalf("unexpected generated password output: %q", text)
	}
	generated := strings.TrimSpace(strings.TrimPrefix(text, marker))
	if len(generated) < 16 {
		t.Fatalf("generated password too short: %d", len(generated))
	}
	if err := db.QueryRow(ctx, `SELECT password_hash FROM admin_users WHERE username='root'`).Scan(&stored); err != nil || strings.Contains(stored, generated) {
		t.Fatalf("generated password stored in plaintext: %v", err)
	}
	signIn := adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "root", "password": generated}, nil, "")
	if signIn.Code != 200 || decodeObject(t, signIn)["mustChangePassword"] != true {
		t.Fatalf("generated sign-in status %d: %s", signIn.Code, signIn.Body.String())
	}
	cookie := responseCookie(signIn)
	csrf := decodeObject(t, signIn)["csrfToken"].(string)
	if rec := adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""); rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "password_change_required" {
		t.Fatalf("password change not enforced: %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/admin/password", map[string]string{"currentPassword": "wrong-current", "newPassword": "changed-password-123"}, cookie, csrf); rec.Code != 401 {
		t.Fatalf("wrong current password status %d", rec.Code)
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/admin/password", map[string]string{"currentPassword": generated, "newPassword": "changed-password-123"}, cookie, csrf); rec.Code != 200 {
		t.Fatalf("password change status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""); rec.Code != 200 {
		t.Fatalf("setup status after password change %d: %s", rec.Code, rec.Body.String())
	}
	output.Reset()
	created, err = provisionDefaultAdministrator(ctx, db, generatedCfg, &output)
	if err != nil || created || output.Len() != 0 {
		t.Fatalf("generated password printed on later start: created=%v out=%q err=%v", created, output.String(), err)
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "root", "password": "changed-password-123"}, nil, ""); rec.Code != 200 {
		t.Fatalf("changed password rejected after restart: %d", rec.Code)
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "root", "password": generated}, nil, ""); rec.Code != 401 {
		t.Fatalf("generated password still active: %d", rec.Code)
	}
	sessionRec := adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "root", "password": "changed-password-123"}, nil, "")
	recoveryCookie := responseCookie(sessionRec)
	if err := recoverAdministrator(ctx, db, "root", "recovered-password-456"); err != nil {
		t.Fatal(err)
	}
	if rec := adminCall(t, app, http.MethodGet, "/v1/projects", nil, recoveryCookie, ""); rec.Code != 401 {
		t.Fatalf("recovery did not revoke existing session: %d", rec.Code)
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "root", "password": "changed-password-123"}, nil, ""); rec.Code != 401 {
		t.Fatalf("old password accepted after recovery: %d", rec.Code)
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "root", "password": "recovered-password-456"}, nil, ""); rec.Code != 200 {
		t.Fatalf("recovered password rejected: %d %s", rec.Code, rec.Body.String())
	}
	if err := recoverAdministrator(ctx, db, "missing", "recovered-password-456"); err == nil {
		t.Fatal("recovery created an unknown administrator")
	}
	var audits int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM admin_audit WHERE action='admin.recover' AND actor='local-recovery'`).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("recovery audit count %d err %v", audits, err)
	}
}

func TestPostgresAdminSetupStatusAndManagement(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	app := newAPI(db, cfg)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")

	steps, next, complete := stepStatuses(t, adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["administrator"]["status"] != "complete" || steps["database"]["status"] != "complete" || steps["credential-key"]["status"] != "action_required" || steps["provider"]["status"] != "blocked" || complete || next != "credential-key" {
		t.Fatalf("unexpected fresh setup status: next=%s complete=%v steps=%v", next, complete, steps)
	}
	if !strings.Contains(steps["provider"]["detail"].(string), "credential-key") {
		t.Fatalf("blocked provider did not name prerequisite: %v", steps["provider"]["detail"])
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "fixture", "baseUrl": "https://api.example.invalid", "apiKey": "provider-secret-key", "enabled": true}, cookie, csrf); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("provider step before credential key status %d: %s", rec.Code, rec.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("key generation status %d: %s", got.Code, got.Body.String())
	}
	steps, next, _ = stepStatuses(t, adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["credential-key"]["status"] != "complete" || steps["provider"]["status"] != "action_required" || next != "provider" {
		t.Fatalf("unexpected status after key: next=%s %v", next, steps)
	}
	providerBody := map[string]any{"id": "fixture", "baseUrl": "https://api.example.invalid", "apiKey": "provider-secret-key", "enabled": true}
	if got := adminCall(t, app, http.MethodPost, "/v1/providers", providerBody, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("provider create status %d: %s", got.Code, got.Body.String())
	}
	duplicateProvider := map[string]any{"id": "fixture", "baseUrl": "https://other.example.invalid", "apiKey": "provider-other-key", "enabled": true}
	if got := adminCall(t, app, http.MethodPost, "/v1/providers", duplicateProvider, cookie, csrf); got.Code != http.StatusConflict {
		t.Fatalf("duplicate provider status %d", got.Code)
	}
	steps, next, _ = stepStatuses(t, adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["provider"]["status"] != "complete" || steps["model"]["status"] != "action_required" || next != "model" {
		t.Fatalf("unexpected status after provider: next=%s %v", next, steps)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/models", map[string]any{"id": "model-one", "providerId": "fixture", "modelSlug": "fixture-model", "enabled": true}, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("model create status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/models", map[string]any{"id": "model-disabled", "providerId": "fixture", "modelSlug": "disabled-model", "enabled": false}, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("disabled model create status %d", got.Code)
	}
	projectBody := map[string]string{"id": "project-one", "repositoryUrl": "https://example.invalid/project-one", "credentialRef": "none", "stableBranch": "main", "sourceRevision": strings.Repeat("b", 40)}
	if got := adminCall(t, app, http.MethodPost, "/v1/projects", projectBody, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("project create status %d: %s", got.Code, got.Body.String())
	}
	projectBody["repositoryUrl"] = "https://example.invalid/overwritten"
	if got := adminCall(t, app, http.MethodPost, "/v1/projects", projectBody, cookie, csrf); got.Code != http.StatusConflict {
		t.Fatalf("duplicate project status %d", got.Code)
	}
	var storedRepo string
	if err := db.QueryRow(ctx, `SELECT repository_url FROM projects WHERE id='project-one'`).Scan(&storedRepo); err != nil || storedRepo != "https://example.invalid/project-one" {
		t.Fatalf("duplicate project overwrote record: %q %v", storedRepo, err)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/project-one/models/planning", map[string]string{"modelId": "model-one"}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("mapping status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/project-one/models/development", map[string]string{"modelId": "model-disabled"}, cookie, csrf); got.Code != http.StatusBadRequest || decodeObject(t, got)["error"] != "model_unavailable" {
		t.Fatalf("disabled model mapping status %d: %s", got.Code, got.Body.String())
	}
	var mappings int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM project_model_mappings WHERE project_id='project-one' AND workload_kind='development'`).Scan(&mappings); err != nil || mappings != 0 {
		t.Fatalf("disabled mapping persisted: %d %v", mappings, err)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/project-one/models/unknown", map[string]string{"modelId": "model-one"}, cookie, csrf); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown workload mapping status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/missing/models/planning", map[string]string{"modelId": "model-one"}, cookie, csrf); got.Code != http.StatusBadRequest || decodeObject(t, got)["error"] != "project_not_found" {
		t.Fatalf("missing project mapping status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/project-one/models/planning", map[string]string{"modelId": "missing-model"}, cookie, csrf); got.Code != http.StatusBadRequest || decodeObject(t, got)["error"] != "model_not_found" {
		t.Fatalf("missing model mapping status %d: %s", got.Code, got.Body.String())
	}
	steps, next, _ = stepStatuses(t, adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["mapping"]["status"] != "complete" || steps["worker"]["status"] != "action_required" || next != "worker" {
		t.Fatalf("unexpected status after mapping: next=%s %v", next, steps)
	}
	createdWorker := adminCall(t, app, http.MethodPost, "/v1/workers", map[string]string{}, cookie, csrf)
	if createdWorker.Code != http.StatusCreated {
		t.Fatalf("worker create status %d: %s", createdWorker.Code, createdWorker.Body.String())
	}
	workerToken := decodeObject(t, createdWorker)["workerToken"].(string)
	workerID := decodeObject(t, createdWorker)["id"].(string)
	if !workerUUID.MatchString(workerID) {
		t.Fatalf("unexpected generated worker UUID %q", workerID)
	}
	workerList := adminCall(t, app, http.MethodGet, "/v1/workers", nil, cookie, "")
	if workerList.Code != 200 || !strings.Contains(workerList.Body.String(), `"id":"`+workerID+`"`) || strings.Contains(workerList.Body.String(), workerToken) || strings.Contains(workerList.Body.String(), "token_hash") {
		t.Fatalf("unsafe worker list %d: %s", workerList.Code, workerList.Body.String())
	}
	registerReq := httptest.NewRequest(http.MethodPost, "/v1/workers/"+workerID+"/register", jsonBody(map[string]any{"capabilities": map[string]string{"runtime": "opencode", "profile": "disposable-fixture", "environment": "nix-flake"}}))
	registerReq.Header.Set("Content-Type", "application/json")
	registerReq.Header.Set("Authorization", "Bearer "+workerToken)
	registered := httptest.NewRecorder()
	app.ServeHTTP(registered, registerReq)
	if registered.Code != 200 || !strings.Contains(registered.Body.String(), `"state":"pending"`) {
		t.Fatalf("register status %d: %s", registered.Code, registered.Body.String())
	}
	steps, next, _ = stepStatuses(t, adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["worker"]["status"] != "action_required" || next != "worker" {
		t.Fatalf("pending worker status: next=%s %v", next, steps)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/active", map[string]string{}, cookie, csrf); got.Code != 200 {
		t.Fatalf("worker activate status %d: %s", got.Code, got.Body.String())
	}
	rotated := adminCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/rotate", map[string]string{}, cookie, csrf)
	if rotated.Code != 200 {
		t.Fatalf("worker rotate status %d: %s", rotated.Code, rotated.Body.String())
	}
	replacement := decodeObject(t, rotated)["workerToken"].(string)
	if replacement == workerToken || strings.Contains(rotated.Body.String(), "token_hash") {
		t.Fatalf("unsafe worker rotation response")
	}
	stateReq := httptest.NewRequest(http.MethodGet, "/v1/workers/"+workerID+"/state", nil)
	stateReq.Header.Set("Authorization", "Bearer "+workerToken)
	stateRec := httptest.NewRecorder()
	app.ServeHTTP(stateRec, stateReq)
	if stateRec.Code != 401 {
		t.Fatalf("rotated worker token still authenticates: %d", stateRec.Code)
	}
	stateReq = httptest.NewRequest(http.MethodGet, "/v1/workers/"+workerID+"/state", nil)
	stateReq.Header.Set("Authorization", "Bearer "+replacement)
	stateRec = httptest.NewRecorder()
	app.ServeHTTP(stateRec, stateReq)
	if stateRec.Code != 200 {
		t.Fatalf("replacement worker token rejected: %d %s", stateRec.Code, stateRec.Body.String())
	}
	steps, next, _ = stepStatuses(t, adminCall(t, app, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["worker"]["status"] != "complete" || steps["forgejo"]["status"] != "action_required" || next != "forgejo" {
		t.Fatalf("unexpected status after worker: next=%s %v", next, steps)
	}

	partialCfg := cfg
	partialCfg.ForgejoURL = "https://forgejo.example.invalid"
	partialApp := newAPI(db, partialCfg)
	steps, next, _ = stepStatuses(t, adminCall(t, partialApp, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["forgejo"]["status"] != "invalid" || next != "forgejo" {
		t.Fatalf("partial forgejo status: next=%s %v", next, steps)
	}
	fullCfg := partialCfg
	fullCfg.ForgejoAuthorization = "forgejo-service-secret"
	fullCfg.ForgejoCIActor = "agent-ci"
	fullCfg.ForgejoCIContext = "ci/test"
	fullApp := newAPI(db, fullCfg)
	steps, next, _ = stepStatuses(t, adminCall(t, fullApp, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["forgejo"]["status"] != "complete" || steps["webhook"]["status"] != "action_required" || next != "webhook" {
		t.Fatalf("complete forgejo status: next=%s %v", next, steps)
	}
	fullCfg.ForgejoWebhookSecret = "forgejo-service-secret"
	collisionApp := newAPI(db, fullCfg)
	steps, _, _ = stepStatuses(t, adminCall(t, collisionApp, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["webhook"]["status"] != "invalid" {
		t.Fatalf("webhook collision not reported: %v", steps["webhook"])
	}
	fullCfg.ForgejoWebhookSecret = "distinct-webhook-secret"
	completeApp := newAPI(db, fullCfg)
	steps, next, complete = stepStatuses(t, adminCall(t, completeApp, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if !complete || next != "complete" || steps["webhook"]["status"] != "complete" {
		t.Fatalf("complete installation status: next=%s complete=%v %v", next, complete, steps)
	}

	var sealed []byte
	if err := db.QueryRow(ctx, `SELECT key_ciphertext FROM api_providers WHERE id='fixture'`).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE api_providers SET key_ciphertext=$1 WHERE id='fixture'`, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	steps, _, _ = stepStatuses(t, adminCall(t, completeApp, http.MethodGet, "/v1/setup-status", nil, cookie, ""))
	if steps["provider"]["status"] != "invalid" {
		t.Fatalf("invalid provider credential not reported: %v", steps["provider"])
	}
	if _, err := db.Exec(ctx, `UPDATE api_providers SET key_ciphertext=$1 WHERE id='fixture'`, sealed); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Exec(ctx, `UPDATE admin_sessions SET last_reauth_at=now()-interval '1 hour' WHERE revoked_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	providerBefore := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "sensitive-provider", "baseUrl": "https://api.example.invalid", "apiKey": "provider-secret-key", "enabled": true}, cookie, csrf)
	if providerBefore.Code != http.StatusForbidden || decodeObject(t, providerBefore)["error"] != "reauthentication_required" {
		t.Fatalf("stale reauth provider status %d: %s", providerBefore.Code, providerBefore.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/admin/reauth", map[string]string{"password": "wrong-password"}, cookie, csrf); got.Code != http.StatusUnauthorized {
		t.Fatalf("wrong reauth status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/admin/reauth", map[string]string{"password": "admin-password-123"}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("reauth status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "sensitive-provider", "baseUrl": "https://api.example.invalid", "apiKey": "provider-secret-key", "enabled": true}, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("provider after reauth status %d: %s", got.Code, got.Body.String())
	}
	if _, err := db.Exec(ctx, `UPDATE admin_sessions SET last_reauth_at=now()-interval '1 hour' WHERE revoked_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/revoked", map[string]string{}, cookie, csrf); got.Code != http.StatusForbidden || decodeObject(t, got)["error"] != "reauthentication_required" {
		t.Fatalf("stale reauth revoke status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/admin/reauth", map[string]string{"password": "admin-password-123"}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("second reauth status %d", got.Code)
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/revoked", map[string]string{}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("revoke after reauth status %d: %s", got.Code, got.Body.String())
	}
	var audits int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM admin_audit WHERE action IN ('admin.reauth','provider.create','worker.state')`).Scan(&audits); err != nil || audits < 5 {
		t.Fatalf("admin audit trail incomplete: %d %v", audits, err)
	}
	_ = ctx
}

func TestPostgresAdminRedactionAndCollisions(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, keyPath := privateKeyConfig(t)
	cfg.AdminToken = "admin-legacy-secret"
	cfg.IntegrationToken = "integration-secret"
	cfg.BootstrapSecret = "bootstrap-secret-123"
	cfg.ForgejoURL = "https://forgejo.example.invalid"
	cfg.ForgejoAuthorization = "forgejo-auth-secret"
	cfg.ForgejoCIActor = "agent-ci"
	cfg.ForgejoCIContext = "ci/test"
	cfg.ForgejoWebhookSecret = "webhook-secret-456"
	app := newAPI(db, cfg)

	if got := adminCall(t, app, http.MethodPost, "/v1/bootstrap", map[string]string{"username": "admin", "password": "bootstrap-secret-123"}, nil, ""); got.Code != http.StatusBadRequest || decodeObject(t, got)["error"] != "credential_purpose_collision" {
		t.Fatalf("bootstrap password collision status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "admin", "password": "admin-password-789"}, nil, ""); got.Code != http.StatusUnauthorized || strings.Contains(got.Body.String(), "admin-password-789") {
		t.Fatalf("unexpected sign-in response %d", got.Code)
	}
	const adminPassword = "admin-password-789"
	cookie, csrf := bootstrapAdmin(t, app, "admin", adminPassword)
	if got := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("key generation status %d: %s", got.Code, got.Body.String())
	}
	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	encryptionKey := strings.TrimSpace(string(keyData))
	for _, secret := range []string{"admin-legacy-secret", "bootstrap-secret-123"} {
		if got := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "collision", "baseUrl": "https://api.example.invalid", "apiKey": secret, "enabled": true}, cookie, csrf); got.Code != http.StatusBadRequest || decodeObject(t, got)["error"] != "credential_purpose_collision" {
			t.Fatalf("provider collision status %d: %s", got.Code, got.Body.String())
		}
	}
	const providerKey = "provider-api-key-secret"
	if got := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "fixture", "baseUrl": "https://api.example.invalid", "apiKey": providerKey, "enabled": true}, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("provider create status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/models", map[string]any{"id": "model-one", "providerId": "fixture", "modelSlug": "fixture-model", "enabled": true}, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("model create status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPost, "/v1/projects", map[string]string{"id": "project-one", "repositoryUrl": "https://example.invalid/project-one", "credentialRef": "none", "stableBranch": "main", "sourceRevision": strings.Repeat("c", 40)}, cookie, csrf); got.Code != http.StatusCreated {
		t.Fatalf("project create status %d: %s", got.Code, got.Body.String())
	}
	if got := adminCall(t, app, http.MethodPut, "/v1/projects/project-one/models/planning", map[string]string{"modelId": "model-one"}, cookie, csrf); got.Code != http.StatusOK {
		t.Fatalf("mapping status %d: %s", got.Code, got.Body.String())
	}
	createdWorker := adminCall(t, app, http.MethodPost, "/v1/workers", map[string]string{"id": testWorkerUUID}, cookie, csrf)
	workerToken := decodeObject(t, createdWorker)["workerToken"].(string)
	registerReq := httptest.NewRequest(http.MethodPost, "/v1/workers/"+testWorkerUUID+"/register", jsonBody(map[string]any{"capabilities": map[string]string{"runtime": "opencode", "profile": "disposable-fixture", "environment": "nix-flake"}}))
	registerReq.Header.Set("Content-Type", "application/json")
	registerReq.Header.Set("Authorization", "Bearer "+workerToken)
	registered := httptest.NewRecorder()
	app.ServeHTTP(registered, registerReq)
	if registered.Code != 200 {
		t.Fatalf("worker register status %d: %s", registered.Code, registered.Body.String())
	}
	var tokenHashHex string
	if err := db.QueryRow(ctx, `SELECT encode(token_hash,'hex') FROM workers WHERE id=$1`, testWorkerUUID).Scan(&tokenHashHex); err != nil || tokenHashHex == "" {
		t.Fatalf("worker token hash missing: %v", err)
	}
	secrets := []string{adminPassword, cookie.Value, encryptionKey, providerKey, workerToken, tokenHashHex, cfg.AdminToken, cfg.IntegrationToken, cfg.BootstrapSecret, cfg.ForgejoAuthorization, cfg.ForgejoWebhookSecret}
	paths := []string{"/v1/admin/session", "/v1/setup-status", "/v1/providers", "/v1/models", "/v1/projects", "/v1/projects/project-one/models", "/v1/workers", "/v1/workers/" + testWorkerUUID, "/v1/chatgpt/credential-key", "/console", "/assets/console.js"}
	for _, path := range paths {
		rec := adminCall(t, app, http.MethodGet, path, nil, cookie, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status %d", path, rec.Code)
		}
		body := rec.Body.String()
		for _, secret := range secrets {
			if strings.Contains(body, secret) {
				t.Fatalf("GET %s leaked a secret", path)
			}
		}
	}
	for _, path := range []string{"/console", "/assets/console.js"} {
		rec := adminCall(t, app, http.MethodGet, path, nil, nil, "")
		if rec.Code != 200 {
			t.Fatalf("public %s status %d", path, rec.Code)
		}
	}
	var audits int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM admin_audit`).Scan(&audits); err != nil || audits == 0 {
		t.Fatalf("missing audit entries: %d %v", audits, err)
	}
	_ = ctx
}

func TestPostgresCredentialKeyAllConnections(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, keyPath := privateKeyConfig(t)
	cfg.AdminToken = "admin"
	app := newAPI(db, cfg)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer admin")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	if got := call("POST", "/v1/chatgpt/credential-key", `{"action":"generate"}`); got.Code != http.StatusCreated {
		t.Fatalf("initial key generation %d: %s", got.Code, got.Body.String())
	}
	original, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	originalKey := strings.TrimSpace(string(original))
	if got := call("POST", "/v1/chatgpt/credential-key", `{"action":"generate"}`); got.Code != http.StatusConflict || decodeObject(t, got)["error"] != "key_already_configured" {
		t.Fatalf("existing key replacement %d: %s", got.Code, got.Body.String())
	}
	if got := call("POST", "/v1/providers", `{"id":"fixture","baseUrl":"https://api.example.invalid","apiKey":"provider-recovery-key","enabled":true}`); got.Code != http.StatusCreated {
		t.Fatalf("provider create %d: %s", got.Code, got.Body.String())
	}
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	if got := call("POST", "/v1/chatgpt/credential-key", `{"action":"generate"}`); got.Code != http.StatusConflict || decodeObject(t, got)["error"] != "existing_connection_requires_key_import" {
		t.Fatalf("generation over provider connection %d: %s", got.Code, got.Body.String())
	}
	wrong := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{4}, 32))
	if got := call("POST", "/v1/chatgpt/credential-key", `{"action":"import","key":"`+wrong+`"}`); got.Code != http.StatusBadRequest || decodeObject(t, got)["error"] != "key_does_not_unlock_connection" {
		t.Fatalf("wrong import %d: %s", got.Code, got.Body.String())
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("wrong import left a key file: %v", err)
	}
	if got := call("POST", "/v1/chatgpt/credential-key", `{"action":"import","key":"`+originalKey+`"}`); got.Code != http.StatusCreated {
		t.Fatalf("recovery import %d: %s", got.Code, got.Body.String())
	}
	if revision, err := (&api{db: db, cfg: cfg}).apiProviderRevision(ctx, "fixture"); err != nil || revision != 1 {
		t.Fatalf("provider not decryptable after recovery: revision=%d err=%v", revision, err)
	}
}
