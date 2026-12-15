package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func policyProjectWithSecrets(id, repositoryURL, sourceRevision string, secretRefs []string) map[string]any {
	policy := policyTestDocument("disposable-fixture", "developer", `"cmd/**", "tests/**", "openspec/changes/**"`)
	quoted := make([]string, 0, len(secretRefs))
	for _, ref := range secretRefs {
		quoted = append(quoted, `"`+ref+`"`)
	}
	policy = strings.Replace(policy, "secretRefs: []", "secretRefs: ["+strings.Join(quoted, ", ")+"]", 1)
	return map[string]any{
		"id": id, "repositoryUrl": repositoryURL, "credentialRef": "none", "stableBranch": "main", "sourceRevision": sourceRevision,
		"roles": map[string]any{"developer": policyTestRole}, "agentPolicy": policy,
	}
}

type secretClaimFixture struct {
	attemptID   string
	jobID       string
	workerID    string
	workerToken string
	fencing     int64
}

func setupSecretClaimFixture(t *testing.T, app http.Handler, cookie *http.Cookie, csrf, projectID string, roleSecretRefs, testSecretRefs []string) secretClaimFixture {
	t.Helper()
	sha := strings.Repeat("a", 40)
	project := policyProjectWithSecrets(projectID, "file:///tmp/"+projectID, sha, roleSecretRefs)
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", project, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create secret project status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "provider-" + projectID, "baseUrl": "https://api.example.invalid", "apiKey": "provider-key-" + projectID, "enabled": true}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create provider status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/models", map[string]any{"id": "model-" + projectID, "providerId": "provider-" + projectID, "modelSlug": "fixture-model", "enabled": true, "capabilities": []string{"coding", "tool-use", "structured-output"}}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create model status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPut, "/v1/projects/"+projectID+"/models/development", map[string]string{"modelId": "model-" + projectID}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("map model status %d: %s", rec.Code, rec.Body.String())
	}
	taskID := "task-" + projectID
	definition, _ := json.Marshal(map[string]any{
		"id": taskID, "revision": 1, "projectId": projectID, "scope": "Run approved test step", "workloadKind": "development",
		"testSteps": []map[string]any{{"name": "external-service", "command": []string{"/bin/sh", "-c", "true"}, "secretRefs": testSecretRefs}},
	})
	createdTask := adminCall(t, app, http.MethodPost, "/v1/projects/"+projectID+"/tasks", taskInput{ID: taskID, Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: definition}, cookie, csrf)
	if createdTask.Code != http.StatusCreated {
		t.Fatalf("create secret task status %d: %s", createdTask.Code, createdTask.Body.String())
	}
	workerRec := adminCall(t, app, http.MethodPost, "/v1/workers", map[string]string{}, cookie, csrf)
	if workerRec.Code != http.StatusCreated {
		t.Fatalf("create worker status %d: %s", workerRec.Code, workerRec.Body.String())
	}
	workerBody := decodeObject(t, workerRec)
	workerID := workerBody["id"].(string)
	workerToken := workerBody["workerToken"].(string)
	registerReq := httptest.NewRequest(http.MethodPost, "/v1/workers/"+workerID+"/register", jsonBody(map[string]any{"capabilities": map[string]string{"runtime": "opencode", "profile": "disposable-fixture", "environment": "nix-flake"}}))
	registerReq.Header.Set("Content-Type", "application/json")
	registerReq.Header.Set("Authorization", "Bearer "+workerToken)
	registerRec := httptest.NewRecorder()
	app.ServeHTTP(registerRec, registerReq)
	if registerRec.Code != http.StatusOK {
		t.Fatalf("register worker status %d: %s", registerRec.Code, registerRec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/active", map[string]string{}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("activate worker status %d: %s", rec.Code, rec.Body.String())
	}
	claimRec := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/claim", workerToken, map[string]any{})
	if claimRec.Code != http.StatusOK {
		t.Fatalf("claim status %d: %s", claimRec.Code, claimRec.Body.String())
	}
	claimBody := decodeObject(t, claimRec)
	return secretClaimFixture{
		attemptID:   claimBody["attemptId"].(string),
		jobID:       claimBody["jobId"].(string),
		workerID:    workerID,
		workerToken: workerToken,
		fencing:     int64(claimBody["fencingToken"].(float64)),
	}
}

func workerCall(t *testing.T, app http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, jsonBody(body))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func issueSecretGrant(t *testing.T, app http.Handler, fixture secretClaimFixture, input map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	payload := map[string]any{"fencingToken": fixture.fencing}
	for key, value := range input {
		payload[key] = value
	}
	return workerCall(t, app, http.MethodPost, "/v1/attempts/"+fixture.attemptID+"/secret-grants", fixture.workerToken, payload)
}

func redeemGrant(t *testing.T, app http.Handler, grantID, grantToken string) *httptest.ResponseRecorder {
	t.Helper()
	return workerCall(t, app, http.MethodPost, "/v1/secret-grants/"+grantID+"/redeem", grantToken, nil)
}

func TestPostgresSecretBrokerLifecycleAndGrants(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	app := newAPI(db, cfg)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("generate credential key status %d: %s", rec.Code, rec.Body.String())
	}
	fixture := setupSecretClaimFixture(t, app, cookie, csrf, "fixture", []string{"mcp-token"}, []string{"external-api", "other-only"})
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", map[string]string{"id": "other", "repositoryUrl": "file:///tmp/other", "credentialRef": "none", "stableBranch": "main", "sourceRevision": strings.Repeat("b", 40)}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create other project status %d: %s", rec.Code, rec.Body.String())
	}

	// Authorization, validation and metadata-only admin responses.
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets", map[string]any{"name": "external-api", "value": "secret-one"}, nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated secret create status %d", rec.Code)
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets", map[string]any{"name": "external-api", "value": "secret-one"}, cookie, ""); rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "csrf_required" {
		t.Fatalf("missing csrf secret status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets", map[string]any{"name": "Bad Name", "value": "x"}, cookie, csrf); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid secret name status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets", map[string]any{"name": "external-api", "environment": "bad/env", "value": "x"}, cookie, csrf); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid secret environment status %d: %s", rec.Code, rec.Body.String())
	}
	created := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets", map[string]any{"name": "external-api", "value": "secret-value-one"}, cookie, csrf)
	if created.Code != http.StatusCreated || strings.Contains(created.Body.String(), "secret-value-one") {
		t.Fatalf("create secret status %d: %s", created.Code, created.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets", map[string]any{"name": "external-api", "value": "duplicate"}, cookie, csrf); rec.Code != http.StatusConflict || decodeObject(t, rec)["error"] != "secret_exists" {
		t.Fatalf("duplicate secret status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets", map[string]any{"name": "mcp-token", "value": "mcp-secret-value"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create mcp secret status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/other/secrets", map[string]any{"name": "other-only", "value": "other-secret-value"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create other secret status %d: %s", rec.Code, rec.Body.String())
	}
	var ciphertextHex, plaintextHex string
	if err := db.QueryRow(ctx, `SELECT encode(v.ciphertext,'hex') FROM secret_versions v JOIN secrets s ON s.id=v.secret_id WHERE s.project_id='fixture' AND s.name='external-api' AND v.version=1`).Scan(&ciphertextHex); err != nil || ciphertextHex == "" || strings.Contains(ciphertextHex, "secret-value-one") || strings.Contains(strings.ToLower(ciphertextHex), "7365637265742d76616c75652d6f6e65") {
		t.Fatalf("unsafe secret ciphertext %q err=%v", ciphertextHex, err)
	}
	if err := db.QueryRow(ctx, `SELECT s.name FROM secret_versions v JOIN secrets s ON s.id=v.secret_id WHERE s.name='external-api'`).Scan(&plaintextHex); err != nil || plaintextHex != "external-api" {
		t.Fatalf("unexpected secret metadata: %v", err)
	}

	rotate := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets/external-api/rotate", map[string]any{"value": "secret-value-two"}, cookie, csrf)
	if rotate.Code != http.StatusOK || decodeObject(t, rotate)["latestVersion"].(float64) != 2 || strings.Contains(rotate.Body.String(), "secret-value-two") {
		t.Fatalf("rotate secret status %d: %s", rotate.Code, rotate.Body.String())
	}
	list := adminCall(t, app, http.MethodGet, "/v1/projects/fixture/secrets", nil, cookie, "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"name":"external-api"`) || strings.Contains(list.Body.String(), "secret-value-two") || strings.Contains(list.Body.String(), "secret-value-one") || strings.Contains(list.Body.String(), "ciphertext") {
		t.Fatalf("unsafe secret list %d: %s", list.Code, list.Body.String())
	}
	detail := adminCall(t, app, http.MethodGet, "/v1/projects/fixture/secrets/external-api", nil, cookie, "")
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), `"latestVersion":2`) || strings.Contains(detail.Body.String(), "secret-value-two") || strings.Contains(detail.Body.String(), "ciphertext") || strings.Contains(detail.Body.String(), "external_ref") {
		t.Fatalf("unsafe secret detail %d: %s", detail.Code, detail.Body.String())
	}
	if rec := adminCall(t, app, http.MethodGet, "/v1/projects/fixture/secrets/missing", nil, cookie, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing secret status %d", rec.Code)
	}
	refs := adminCall(t, app, http.MethodGet, "/v1/projects/fixture/secret-references", nil, cookie, "")
	if refs.Code != http.StatusOK || !strings.Contains(refs.Body.String(), `"name":"mcp-token"`) || !strings.Contains(refs.Body.String(), `"configured":true`) {
		t.Fatalf("secret references %d: %s", refs.Code, refs.Body.String())
	}

	// Grant issuance and redemption boundaries.
	if rec := issueSecretGrant(t, app, fixture, map[string]any{"name": "external-api", "purpose": "approval"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid purpose status %d: %s", rec.Code, rec.Body.String())
	}
	badFence := issueSecretGrant(t, app, fixture, map[string]any{"fencingToken": fixture.fencing + 1, "name": "external-api", "purpose": "test-step", "step": "external-service"})
	if badFence.Code != http.StatusConflict || decodeObject(t, badFence)["error"] != "stale_lease" {
		t.Fatalf("wrong fencing grant status %d: %s", badFence.Code, badFence.Body.String())
	}
	wrongProject := issueSecretGrant(t, app, fixture, map[string]any{"name": "other-only", "purpose": "test-step", "step": "external-service"})
	if wrongProject.Code != http.StatusForbidden || decodeObject(t, wrongProject)["error"] != "secret_unavailable" {
		t.Fatalf("wrong project grant status %d: %s", wrongProject.Code, wrongProject.Body.String())
	}
	wrongEnvironment := issueSecretGrant(t, app, fixture, map[string]any{"name": "external-api", "environment": "production", "purpose": "test-step", "step": "external-service"})
	if wrongEnvironment.Code != http.StatusForbidden || decodeObject(t, wrongEnvironment)["error"] != "secret_unavailable" {
		t.Fatalf("wrong environment grant status %d: %s", wrongEnvironment.Code, wrongEnvironment.Body.String())
	}
	unapproved := issueSecretGrant(t, app, fixture, map[string]any{"name": "mcp-token", "purpose": "test-step", "step": "external-service"})
	if unapproved.Code != http.StatusForbidden || decodeObject(t, unapproved)["error"] != "secret_not_approved" {
		t.Fatalf("unapproved secret grant status %d: %s", unapproved.Code, unapproved.Body.String())
	}
	agentUnapproved := issueSecretGrant(t, app, fixture, map[string]any{"name": "external-api", "purpose": "agent-runtime"})
	if agentUnapproved.Code != http.StatusForbidden || decodeObject(t, agentUnapproved)["error"] != "secret_not_approved" {
		t.Fatalf("unapproved agent-runtime grant status %d: %s", agentUnapproved.Code, agentUnapproved.Body.String())
	}
	agentGrant := issueSecretGrant(t, app, fixture, map[string]any{"name": "mcp-token", "purpose": "agent-runtime"})
	if agentGrant.Code != http.StatusCreated || strings.Contains(agentGrant.Body.String(), "mcp-secret-value") {
		t.Fatalf("agent-runtime grant status %d: %s", agentGrant.Code, agentGrant.Body.String())
	}
	agentGrantBody := decodeObject(t, agentGrant)
	agentRedeem := redeemGrant(t, app, agentGrantBody["grantId"].(string), agentGrantBody["grantToken"].(string))
	if agentRedeem.Code != http.StatusOK || decodeObject(t, agentRedeem)["value"] != "mcp-secret-value" {
		t.Fatalf("agent-runtime redeem status %d: %s", agentRedeem.Code, agentRedeem.Body.String())
	}

	grant := issueSecretGrant(t, app, fixture, map[string]any{"name": "external-api", "purpose": "test-step", "step": "external-service", "ttlSeconds": 30})
	if grant.Code != http.StatusCreated {
		t.Fatalf("grant issue status %d: %s", grant.Code, grant.Body.String())
	}
	grantBody := decodeObject(t, grant)
	grantID := grantBody["grantId"].(string)
	grantToken := grantBody["grantToken"].(string)
	if len(grantToken) != 64 || strings.Contains(grant.Body.String(), "secret-value-two") || grantBody["version"].(float64) != 2 {
		t.Fatalf("unsafe grant response: %v", grantBody)
	}
	var storedHash, storedText string
	if err := db.QueryRow(ctx, `SELECT encode(token_hash,'hex') FROM secret_grants WHERE id=$1`, grantID).Scan(&storedHash); err != nil || len(storedHash) == 0 || storedHash == grantToken {
		t.Fatalf("unsafe grant token hash %q err=%v", storedHash, err)
	}
	if rec := redeemGrant(t, app, grantID, strings.Repeat("0", 64)); rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "invalid_grant" {
		t.Fatalf("wrong grant token status %d: %s", rec.Code, rec.Body.String())
	}
	redeemed := redeemGrant(t, app, grantID, grantToken)
	if redeemed.Code != http.StatusOK || decodeObject(t, redeemed)["value"] != "secret-value-two" || !strings.Contains(redeemed.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("redeem status %d cache=%s: %s", redeemed.Code, redeemed.Header().Get("Cache-Control"), redeemed.Body.String())
	}
	if repeated := redeemGrant(t, app, grantID, grantToken); repeated.Code != http.StatusConflict || decodeObject(t, repeated)["error"] != "grant_already_used" {
		t.Fatalf("repeated redeem status %d: %s", repeated.Code, repeated.Body.String())
	}

	expiredGrant := issueSecretGrant(t, app, fixture, map[string]any{"name": "external-api", "purpose": "test-step", "step": "external-service"})
	expiredBody := decodeObject(t, expiredGrant)
	if _, err := db.Exec(ctx, `UPDATE secret_grants SET expires_at=now()-interval '1 second' WHERE id=$1`, expiredBody["grantId"].(string)); err != nil {
		t.Fatal(err)
	}
	if rec := redeemGrant(t, app, expiredBody["grantId"].(string), expiredBody["grantToken"].(string)); rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "grant_expired" {
		t.Fatalf("expired grant status %d: %s", rec.Code, rec.Body.String())
	}

	// Revoking a version stops new grants; repeated revocation is idempotent.
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets/external-api/revoke", map[string]any{"version": 2}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("revoke version status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets/external-api/revoke", map[string]any{"version": 2}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("idempotent revoke version status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := issueSecretGrant(t, app, fixture, map[string]any{"name": "external-api", "purpose": "test-step", "step": "external-service"}); rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "secret_unavailable" {
		t.Fatalf("grant for revoked version status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets/external-api/rotate", map[string]any{"value": "secret-value-three"}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("rotate after version revoke status %d: %s", rec.Code, rec.Body.String())
	}
	jobGrant := issueSecretGrant(t, app, fixture, map[string]any{"name": "external-api", "purpose": "test-step", "step": "external-service"})
	jobGrantBody := decodeObject(t, jobGrant)
	completed := workerCall(t, app, http.MethodPost, "/v1/attempts/"+fixture.attemptID+"/complete", fixture.workerToken, map[string]any{"fencingToken": fixture.fencing, "exitStatus": 0, "result": map[string]any{"changedFiles": []string{}}})
	if completed.Code != http.StatusOK {
		t.Fatalf("complete attempt status %d: %s", completed.Code, completed.Body.String())
	}
	if rec := redeemGrant(t, app, jobGrantBody["grantId"].(string), jobGrantBody["grantToken"].(string)); rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "attempt_not_running" {
		t.Fatalf("grant after job completion status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets/external-api/revoke", map[string]any{}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("revoke secret status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/fixture/secrets/external-api/rotate", map[string]any{"value": "blocked"}, cookie, csrf); rec.Code != http.StatusConflict || decodeObject(t, rec)["error"] != "secret_disabled" {
		t.Fatalf("rotate disabled secret status %d: %s", rec.Code, rec.Body.String())
	}

	// Grant history and audit survive restart without values.
	app2 := newAPI(db, cfg)
	grants := adminCall(t, app2, http.MethodGet, "/v1/projects/fixture/secret-grants", nil, cookie, "")
	if grants.Code != http.StatusOK || !strings.Contains(grants.Body.String(), grantID) || strings.Contains(grants.Body.String(), "secret-value-two") || strings.Contains(grants.Body.String(), grantToken) {
		t.Fatalf("unsafe grant history %d: %s", grants.Code, grants.Body.String())
	}
	if err := db.QueryRow(ctx, `SELECT coalesce(string_agg(secret_name||'|'||action||'|'||target||'|'||outcome||'|'||coalesce(actor,''), ''), '') FROM secret_audit`).Scan(&storedText); err != nil || storedText == "" {
		t.Fatalf("missing secret audit: %q %v", storedText, err)
	}
	for _, expected := range []string{"secret.create", "secret.rotate", "secret.revoke", "grant.issue", "grant.use"} {
		if !strings.Contains(storedText, expected) {
			t.Fatalf("secret audit missing %s: %s", expected, storedText)
		}
	}
	for _, secretValue := range []string{"secret-value-one", "secret-value-two", "secret-value-three", "mcp-secret-value", "other-secret-value", grantToken} {
		if strings.Contains(storedText, secretValue) || strings.Contains(grants.Body.String(), secretValue) || strings.Contains(detail.Body.String(), secretValue) {
			t.Fatalf("secret value leaked into metadata/audit: %s", secretValue)
		}
	}
	var revokeEvents int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM secret_audit WHERE event_key LIKE 'secret.revoke:%:v2'`).Scan(&revokeEvents); err != nil || revokeEvents != 1 {
		t.Fatalf("revoke audit was not idempotent: %d %v", revokeEvents, err)
	}
	var adminLog string
	if err := db.QueryRow(ctx, `SELECT coalesce(string_agg(actor||'|'||action||'|'||coalesce(target,''), ''), '') FROM admin_audit`).Scan(&adminLog); err != nil || strings.Contains(adminLog, "secret-value") || strings.Contains(adminLog, "mcp-secret") {
		t.Fatalf("secret value leaked into admin audit: %v", err)
	}
}

func TestPostgresSecretVaultBackendFailClosed(t *testing.T) {
	var mu sync.Mutex
	versions := map[string]int{}
	values := map[string]map[int]string{}
	wrongVersion := false
	unavailable := false
	rejectToken := false
	var requests int
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requests++
		if rejectToken || r.Header.Get("X-Vault-Token") != "vault-token" {
			http.Error(w, "denied", http.StatusForbidden)
			return
		}
		if unavailable {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			var body map[string]map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				http.Error(w, "bad", http.StatusBadRequest)
				return
			}
			versions[r.URL.Path]++
			version := versions[r.URL.Path]
			if values[r.URL.Path] == nil {
				values[r.URL.Path] = map[int]string{}
			}
			values[r.URL.Path][version] = body["data"]["value"]
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"version": version}})
		case http.MethodGet:
			version := versions[r.URL.Path]
			if wrongVersion {
				version++
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"data":     map[string]string{"value": values[r.URL.Path][versions[r.URL.Path]]},
				"metadata": map[string]any{"version": version, "destroyed": false},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer stub.Close()
	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	cfg.SecretBackend = "vault"
	cfg.VaultAddr = stub.URL
	cfg.VaultToken = "vault-token"
	cfg.VaultMount = "secret"
	cfg.VaultPathPrefix = "agent-platform"
	app := newAPI(db, cfg)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("generate credential key status %d", rec.Code)
	}
	fixture := setupSecretClaimFixture(t, app, cookie, csrf, "vault-project", nil, []string{"external-api"})

	created := adminCall(t, app, http.MethodPost, "/v1/projects/vault-project/secrets", map[string]any{"name": "external-api", "value": "vault-value-one"}, cookie, csrf)
	if created.Code != http.StatusCreated || strings.Contains(created.Body.String(), "vault-value-one") {
		t.Fatalf("create vault secret status %d: %s", created.Code, created.Body.String())
	}
	var backend string
	var ciphertext []byte
	var externalRef string
	if err := db.QueryRow(ctx, `SELECT backend,ciphertext,coalesce(external_ref,'') FROM secret_versions v JOIN secrets s ON s.id=v.secret_id WHERE s.project_id='vault-project' AND s.name='external-api' AND v.version=1`).Scan(&backend, &ciphertext, &externalRef); err != nil || backend != "vault" || len(ciphertext) != 0 || externalRef == "" || strings.Contains(externalRef, "vault-value-one") {
		t.Fatalf("unsafe vault secret storage backend=%q ciphertext=%v ref=%q err=%v", backend, len(ciphertext), externalRef, err)
	}
	rotated := adminCall(t, app, http.MethodPost, "/v1/projects/vault-project/secrets/external-api/rotate", map[string]any{"value": "vault-value-two"}, cookie, csrf)
	if rotated.Code != http.StatusOK || decodeObject(t, rotated)["latestVersion"].(float64) != 2 {
		t.Fatalf("rotate vault secret status %d: %s", rotated.Code, rotated.Body.String())
	}
	grant := issueSecretGrant(t, app, fixture, map[string]any{"name": "external-api", "purpose": "test-step", "step": "external-service"})
	if grant.Code != http.StatusCreated {
		t.Fatalf("vault grant status %d: %s", grant.Code, grant.Body.String())
	}
	grantBody := decodeObject(t, grant)
	grantID := grantBody["grantId"].(string)
	grantToken := grantBody["grantToken"].(string)

	mu.Lock()
	wrongVersion = true
	mu.Unlock()
	mismatch := redeemGrant(t, app, grantID, grantToken)
	if mismatch.Code != http.StatusConflict || decodeObject(t, mismatch)["error"] != "secret_backend_version_mismatch" {
		t.Fatalf("vault version mismatch status %d: %s", mismatch.Code, mismatch.Body.String())
	}
	var usedAt *string
	if err := db.QueryRow(ctx, `SELECT used_at::text FROM secret_grants WHERE id=$1`, grantID).Scan(&usedAt); err != nil || usedAt != nil {
		t.Fatalf("failed redemption consumed grant: usedAt=%v err=%v", usedAt, err)
	}
	mu.Lock()
	wrongVersion = false
	unavailable = true
	mu.Unlock()
	down := redeemGrant(t, app, grantID, grantToken)
	if down.Code != http.StatusServiceUnavailable || decodeObject(t, down)["error"] != "secret_backend_unavailable" {
		t.Fatalf("vault unavailable redemption status %d: %s", down.Code, down.Body.String())
	}
	if err := db.QueryRow(ctx, `SELECT used_at::text FROM secret_grants WHERE id=$1`, grantID).Scan(&usedAt); err != nil || usedAt != nil {
		t.Fatalf("unavailable redemption consumed grant: usedAt=%v err=%v", usedAt, err)
	}
	mu.Lock()
	unavailable = false
	mu.Unlock()
	redeemed := redeemGrant(t, app, grantID, grantToken)
	if redeemed.Code != http.StatusOK || decodeObject(t, redeemed)["value"] != "vault-value-two" {
		t.Fatalf("vault redeem status %d: %s", redeemed.Code, redeemed.Body.String())
	}

	mu.Lock()
	rejectToken = true
	mu.Unlock()
	failedCreate := adminCall(t, app, http.MethodPost, "/v1/projects/vault-project/secrets", map[string]any{"name": "blocked-secret", "value": "blocked-value"}, cookie, csrf)
	if failedCreate.Code != http.StatusServiceUnavailable || decodeObject(t, failedCreate)["error"] != "secret_backend_unavailable" {
		t.Fatalf("vault auth failure create status %d: %s", failedCreate.Code, failedCreate.Body.String())
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM secrets WHERE project_id='vault-project' AND name='blocked-secret'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed vault create persisted metadata: %d %v", count, err)
	}
	mu.Lock()
	rejectToken = false
	mu.Unlock()
	var auditText string
	if err := db.QueryRow(ctx, `SELECT coalesce(string_agg(secret_name||'|'||action||'|'||target||'|'||outcome, ''), '') FROM secret_audit`).Scan(&auditText); err != nil || strings.Contains(auditText, "vault-value") || strings.Contains(auditText, "blocked-value") {
		t.Fatalf("vault audit leaked value: %q err=%v", auditText, err)
	}
	mu.Lock()
	if requests < 4 {
		t.Fatalf("expected vault requests to be exercised, got %d", requests)
	}
	mu.Unlock()
}
