package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func botCall(t *testing.T, app http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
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

func createTestProject(t *testing.T, app http.Handler, cookie *http.Cookie, csrf, id, repoURL string) {
	t.Helper()
	rec := adminCall(t, app, http.MethodPost, "/v1/projects", map[string]string{"id": id, "repositoryUrl": repoURL, "credentialRef": "none", "stableBranch": "main", "sourceRevision": strings.Repeat("a", 40)}, cookie, csrf)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project %s status %d: %s", id, rec.Code, rec.Body.String())
	}
}

func TestPostgresProjectBotLifecycleAndAuthorization(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	cfg.ForgejoURL = "https://forgejo.example.invalid"
	app := newAPI(db, cfg)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("generate credential key status %d: %s", rec.Code, rec.Body.String())
	}
	createTestProject(t, app, cookie, csrf, "fixture", "https://forgejo.example.invalid/fixture/fixture.git")
	createTestProject(t, app, cookie, csrf, "other", "https://forgejo.example.invalid/other/repo.git")

	baseBot := map[string]any{"projectId": "fixture", "forgejoUser": "project-bot", "forgejoToken": "bot-forgejo-secret", "scopes": []string{"request:create", "branch:push", "comment:write", "review:read"}, "branchPattern": "bot/bot-one/*"}
	if rec := adminCall(t, app, http.MethodPost, "/v1/bots", baseBot, nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated bot create status %d", rec.Code)
	}
	unknown := map[string]any{"id": "bad-bot", "projectId": "fixture", "forgejoUser": "project-bot", "forgejoToken": "bot-forgejo-secret", "scopes": []string{"admin:all"}}
	if rec := adminCall(t, app, http.MethodPost, "/v1/bots", unknown, cookie, csrf); rec.Code != http.StatusBadRequest || decodeObject(t, rec)["error"] != "invalid_bot_scopes" {
		t.Fatalf("unknown scope status %d: %s", rec.Code, rec.Body.String())
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM project_bots`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rejected bot persisted: %d %v", count, err)
	}
	baseBot["id"] = "bot-one"
	created := adminCall(t, app, http.MethodPost, "/v1/bots", baseBot, cookie, csrf)
	if created.Code != http.StatusCreated {
		t.Fatalf("create bot status %d: %s", created.Code, created.Body.String())
	}
	createdBody := decodeObject(t, created)
	apiKey, _ := createdBody["apiKey"].(string)
	if len(apiKey) != 64 || strings.Contains(created.Body.String(), "bot-forgejo-secret") {
		t.Fatalf("unsafe create bot response: %s", created.Body.String())
	}
	var hashHex, ciphertext string
	if err := db.QueryRow(ctx, `SELECT encode(key_hash,'hex') FROM bot_api_keys WHERE bot_id='bot-one'`).Scan(&hashHex); err != nil || hashHex == "" || hashHex == apiKey {
		t.Fatalf("unsafe bot key hash %q err %v", hashHex, err)
	}
	if err := db.QueryRow(ctx, `SELECT encode(token_ciphertext,'hex') FROM bot_forgejo_credentials WHERE bot_id='bot-one'`).Scan(&ciphertext); err != nil || ciphertext == "" || strings.Contains(ciphertext, "bot-forgejo-secret") {
		t.Fatalf("unsafe bot Forgejo credential storage: %q %v", ciphertext, err)
	}
	inspect := adminCall(t, app, http.MethodGet, "/v1/bots/bot-one", nil, cookie, "")
	if inspect.Code != http.StatusOK || strings.Contains(inspect.Body.String(), apiKey) || strings.Contains(inspect.Body.String(), "bot-forgejo-secret") || strings.Contains(inspect.Body.String(), "key_hash") {
		t.Fatalf("unsafe bot inspect %d: %s", inspect.Code, inspect.Body.String())
	}
	inspectBody := decodeObject(t, inspect)
	if inspectBody["projectId"] != "fixture" || inspectBody["state"] != "active" || inspectBody["forgejoUser"] != "project-bot" {
		t.Fatalf("missing bot metadata: %v", inspectBody)
	}
	list := adminCall(t, app, http.MethodGet, "/v1/bots", nil, cookie, "")
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), apiKey) || strings.Contains(list.Body.String(), "bot-forgejo-secret") {
		t.Fatalf("unsafe bot list %d: %s", list.Code, list.Body.String())
	}

	if rec := botCall(t, app, http.MethodPost, "/v1/projects/other/bot/requests", apiKey, map[string]any{}); rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "wrong_project" {
		t.Fatalf("cross-project bot call status %d: %s", rec.Code, rec.Body.String())
	}
	narrow := map[string]any{"id": "bot-narrow", "projectId": "fixture", "forgejoUser": "narrow-bot", "forgejoToken": "narrow-bot-secret", "scopes": []string{"review:read"}, "branchPattern": "bot/narrow/*"}
	createdNarrow := adminCall(t, app, http.MethodPost, "/v1/bots", narrow, cookie, csrf)
	if createdNarrow.Code != http.StatusCreated {
		t.Fatalf("narrow bot create status %d: %s", createdNarrow.Code, createdNarrow.Body.String())
	}
	narrowAPIKey := decodeObject(t, createdNarrow)["apiKey"].(string)
	if rec := botCall(t, app, http.MethodPost, "/v1/projects/fixture/bot/push-grants", narrowAPIKey, map[string]any{"branch": "bot/narrow/feature"}); rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "insufficient_scope" {
		t.Fatalf("missing scope status %d: %s", rec.Code, rec.Body.String())
	}
	for _, check := range []struct{ method, path string }{{http.MethodPost, "/v1/approvals"}, {http.MethodGet, "/v1/bots"}, {http.MethodPost, "/v1/jobs/missing/publish"}} {
		if rec := botCall(t, app, check.method, check.path, apiKey, map[string]any{}); rec.Code != http.StatusUnauthorized {
			t.Fatalf("bot key reached %s %s status %d: %s", check.method, check.path, rec.Code, rec.Body.String())
		}
	}
	if rec := botCall(t, app, http.MethodPost, "/v1/projects/fixture/bot/push-grants", apiKey, map[string]any{"branch": "main"}); rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "branch_not_allowed" {
		t.Fatalf("disallowed branch grant status %d: %s", rec.Code, rec.Body.String())
	}
	grantRec := botCall(t, app, http.MethodPost, "/v1/projects/fixture/bot/push-grants", apiKey, map[string]any{"branch": "bot/bot-one/feature", "ttlSeconds": 120})
	if grantRec.Code != http.StatusCreated {
		t.Fatalf("push grant status %d: %s", grantRec.Code, grantRec.Body.String())
	}
	grant := decodeObject(t, grantRec)
	grantID := grant["grantId"].(string)
	gitToken := grant["gitToken"].(string)
	if len(gitToken) != 64 || !strings.HasPrefix(grant["gitURL"].(string), "http://127.0.0.1:8080/v1/bot-git/"+grantID) {
		t.Fatalf("unsafe grant response: %v", grant)
	}
	var grantHashHex string
	if err := db.QueryRow(ctx, `SELECT encode(token_hash,'hex') FROM bot_git_grants WHERE id=$1`, grantID).Scan(&grantHashHex); err != nil || grantHashHex == "" || grantHashHex == gitToken {
		t.Fatalf("unsafe grant storage %q err %v", grantHashHex, err)
	}
	wrongRepoReq := httptest.NewRequest(http.MethodGet, "/v1/bot-git/"+grantID+"/other/repo.git/info/refs?service=git-receive-pack", nil)
	wrongRepoReq.Header.Set("Authorization", "Bearer "+gitToken)
	wrongRepo := httptest.NewRecorder()
	app.ServeHTTP(wrongRepo, wrongRepoReq)
	if wrongRepo.Code != http.StatusForbidden || decodeObject(t, wrongRepo)["error"] != "wrong_repository" {
		t.Fatalf("wrong repository grant status %d: %s", wrongRepo.Code, wrongRepo.Body.String())
	}
	if _, err := db.Exec(ctx, `UPDATE bot_git_grants SET expires_at=now()-interval '1 second' WHERE id=$1`, grantID); err != nil {
		t.Fatal(err)
	}
	expiredReq := httptest.NewRequest(http.MethodGet, "/v1/bot-git/"+grantID+"/fixture/fixture.git/info/refs?service=git-receive-pack", nil)
	expiredReq.Header.Set("Authorization", "Bearer "+gitToken)
	expired := httptest.NewRecorder()
	app.ServeHTTP(expired, expiredReq)
	if expired.Code != http.StatusForbidden || decodeObject(t, expired)["error"] != "bot_git_grant_expired" {
		t.Fatalf("expired grant status %d: %s", expired.Code, expired.Body.String())
	}

	rotated := adminCall(t, app, http.MethodPost, "/v1/bots/bot-one/rotate", map[string]any{}, cookie, csrf)
	if rotated.Code != http.StatusOK {
		t.Fatalf("rotate bot status %d: %s", rotated.Code, rotated.Body.String())
	}
	newKey := decodeObject(t, rotated)["apiKey"].(string)
	if newKey == apiKey || len(newKey) != 64 {
		t.Fatal("rotation did not issue a new key")
	}
	if rec := botCall(t, app, http.MethodPost, "/v1/projects/fixture/bot/push-grants", apiKey, map[string]any{"branch": "bot/bot-one/feature"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("rotated old key still authorized: %d", rec.Code)
	}
	if rec := botCall(t, app, http.MethodPost, "/v1/projects/other/bot/push-grants", newKey, map[string]any{"branch": "bot/bot-one/feature"}); rec.Code != http.StatusForbidden || decodeObject(t, rec)["error"] != "wrong_project" {
		t.Fatalf("replacement key did not authenticate: %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/bots/bot-one/revoke", map[string]any{}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("revoke bot status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := botCall(t, app, http.MethodPost, "/v1/projects/fixture/bot/push-grants", newKey, map[string]any{"branch": "bot/bot-one/feature"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked bot key still authorized: %d", rec.Code)
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/bots/bot-one/rotate", map[string]any{}, cookie, csrf); rec.Code != http.StatusConflict || decodeObject(t, rec)["error"] != "bot_revoked" {
		t.Fatalf("rotate revoked bot status %d: %s", rec.Code, rec.Body.String())
	}

	expiryBot := map[string]any{"id": "bot-expiring", "projectId": "fixture", "forgejoUser": "expiry-bot", "forgejoToken": "expiry-bot-secret", "scopes": []string{"request:create"}, "expiresAt": time.Now().UTC().Add(time.Hour).Format(time.RFC3339)}
	expiryRec := adminCall(t, app, http.MethodPost, "/v1/bots", expiryBot, cookie, csrf)
	if expiryRec.Code != http.StatusCreated {
		t.Fatalf("expiring bot create status %d: %s", expiryRec.Code, expiryRec.Body.String())
	}
	expiryKey := decodeObject(t, expiryRec)["apiKey"].(string)
	if _, err := db.Exec(ctx, `UPDATE bot_api_keys SET expires_at=now()-interval '1 second' WHERE bot_id='bot-expiring'`); err != nil {
		t.Fatal(err)
	}
	if rec := botCall(t, app, http.MethodPost, "/v1/projects/fixture/bot/requests", expiryKey, map[string]any{}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired bot key still authorized: %d", rec.Code)
	}
	auditRec := adminCall(t, app, http.MethodGet, "/v1/bots/bot-one/audit", nil, cookie, "")
	if auditRec.Code != http.StatusOK || strings.Contains(auditRec.Body.String(), apiKey) || strings.Contains(auditRec.Body.String(), newKey) || strings.Contains(auditRec.Body.String(), "bot-forgejo-secret") {
		t.Fatalf("unsafe bot audit %d: %s", auditRec.Code, auditRec.Body.String())
	}
	auditBody := auditRec.Body.String()
	for _, action := range []string{`"action":"project.mismatch"`, `"action":"branch.push_grant"`, `"action":"key.rotate"`, `"action":"bot.revoke"`, `"action":"auth.denied"`} {
		if !strings.Contains(auditBody, action) {
			t.Fatalf("bot audit missing %s: %s", action, auditBody)
		}
	}
	narrowAudit := adminCall(t, app, http.MethodGet, "/v1/bots/bot-narrow/audit", nil, cookie, "")
	if narrowAudit.Code != http.StatusOK || !strings.Contains(narrowAudit.Body.String(), `"action":"scope.denied"`) || strings.Contains(narrowAudit.Body.String(), narrowAPIKey) {
		t.Fatalf("narrow bot audit missing scope denial or leaked key: %d %s", narrowAudit.Code, narrowAudit.Body.String())
	}
}

func TestPostgresProjectBotBrokerBoundary(t *testing.T) {
	headCommit := strings.Repeat("d", 40)
	expectedAuthorization := "Basic " + base64.StdEncoding.EncodeToString([]byte("project-bot:broker-bot-token"))
	created := false
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != expectedAuthorization {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/fixture/fixture/pulls":
			if created {
				_ = json.NewEncoder(w).Encode([]map[string]any{{"number": 7, "draft": true, "head": map[string]any{"sha": headCommit, "ref": "bot/feature"}}})
			} else {
				_ = json.NewEncoder(w).Encode([]map[string]any{})
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/fixture/fixture/pulls":
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["base"] != "main" || body["head"] != "bot/feature" || !strings.HasPrefix(body["title"].(string), "WIP: ") {
				http.Error(w, "bad draft request", http.StatusBadRequest)
				return
			}
			created = true
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 7, "draft": true, "head": map[string]any{"sha": headCommit, "ref": "bot/feature"}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/fixture/fixture/pulls/7":
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 7, "draft": true, "head": map[string]any{"sha": headCommit, "ref": "bot/feature"}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/fixture/fixture/pulls/7/reviews":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"state": "COMMENTED", "commit_id": headCommit, "reviewer": map[string]any{"login": "project-bot"}}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/fixture/fixture/statuses/"+headCommit:
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 1, "context": "ci/test", "status": "success"}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/fixture/fixture/issues/7/comments":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["body"] == "" {
				http.Error(w, "bad comment", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 42, "html_url": "http://forgejo.invalid/fixture/fixture/pulls/7#issuecomment-42"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer stub.Close()

	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	cfg.ForgejoURL = stub.URL
	app := newAPI(db, cfg)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("generate credential key status %d: %s", rec.Code, rec.Body.String())
	}
	createTestProject(t, app, cookie, csrf, "fixture", stub.URL+"/fixture/fixture.git")
	botBody := map[string]any{"id": "broker-bot", "projectId": "fixture", "forgejoUser": "project-bot", "forgejoToken": "broker-bot-token", "scopes": []string{"request:create", "branch:push", "comment:write", "review:read"}, "branchPattern": "bot/*"}
	botRec := adminCall(t, app, http.MethodPost, "/v1/bots", botBody, cookie, csrf)
	if botRec.Code != http.StatusCreated {
		t.Fatalf("create broker bot status %d: %s", botRec.Code, botRec.Body.String())
	}
	apiKey := decodeObject(t, botRec)["apiKey"].(string)

	requestRec := botCall(t, app, http.MethodPost, "/v1/projects/fixture/bot/requests", apiKey, map[string]any{"branch": "bot/feature", "headCommit": headCommit, "title": "Bot change"})
	if requestRec.Code != http.StatusCreated {
		t.Fatalf("bot request status %d: %s", requestRec.Code, requestRec.Body.String())
	}
	requestBody := decodeObject(t, requestRec)
	if requestBody["pullRequestNumber"].(float64) != 7 || requestBody["draft"] != true || requestBody["botId"] != "broker-bot" {
		t.Fatalf("unexpected bot request response: %v", requestBody)
	}
	repeatRec := botCall(t, app, http.MethodPost, "/v1/projects/fixture/bot/requests", apiKey, map[string]any{"branch": "bot/feature", "headCommit": headCommit, "title": "Bot change"})
	if repeatRec.Code != http.StatusOK || strings.Contains(repeatRec.Body.String(), apiKey) {
		t.Fatalf("idempotent bot request status %d: %s", repeatRec.Code, repeatRec.Body.String())
	}
	commentRec := botCall(t, app, http.MethodPost, "/v1/projects/fixture/bot/comments", apiKey, map[string]any{"targetType": "pull", "number": 7, "body": "Bot comment claims APPROVED"})
	if commentRec.Code != http.StatusCreated || decodeObject(t, commentRec)["id"].(float64) != 42 {
		t.Fatalf("bot comment status %d: %s", commentRec.Code, commentRec.Body.String())
	}
	readRec := botCall(t, app, http.MethodGet, "/v1/projects/fixture/bot/pulls/7", apiKey, nil)
	if readRec.Code != http.StatusOK {
		t.Fatalf("bot review read status %d: %s", readRec.Code, readRec.Body.String())
	}
	readBody := decodeObject(t, readRec)
	if len(readBody["reviews"].([]any)) != 1 || len(readBody["statuses"].([]any)) != 1 || strings.Contains(readRec.Body.String(), "broker-bot-token") {
		t.Fatalf("unexpected bot review read: %s", readRec.Body.String())
	}
	if rec := botCall(t, app, http.MethodPost, "/v1/approvals", apiKey, map[string]any{"jobId": "job", "reviewedCommit": headCommit, "actorRef": "project-bot", "source": "api-human", "evidence": map[string]any{}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bot supplied approval status %d: %s", rec.Code, rec.Body.String())
	}
	var approvals int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM approvals`).Scan(&approvals); err != nil || approvals != 0 {
		t.Fatalf("bot comment or call created approval record: %d %v", approvals, err)
	}
	rows, err := db.Query(ctx, `SELECT action,target,outcome FROM bot_audit WHERE bot_id='broker-bot' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	actions := map[string]bool{}
	for rows.Next() {
		var action, target, outcome string
		if err := rows.Scan(&action, &target, &outcome); err != nil {
			t.Fatal(err)
		}
		actions[action] = true
		if strings.Contains(target, apiKey) || strings.Contains(target, "broker-bot-token") {
			t.Fatalf("bot audit leaked secret: %s", target)
		}
	}
	for _, expected := range []string{"auth", "request.create", "comment.create", "review.read"} {
		if !actions[expected] {
			t.Fatalf("bot audit missing %s: %v", expected, actions)
		}
	}
}
