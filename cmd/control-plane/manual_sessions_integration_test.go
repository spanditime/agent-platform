package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const manualProjectManifest = `apiVersion: platform/v1alpha1
kind: Project
metadata: {id: manual-proj}
knowledge:
  changes: openspec/changes
execution:
  maxParallelAgents: 1
  sandbox:
    backend: docker-sandboxes
    kit: docker.io/sbx/opencode:latest
    kits: [docker.io/matthisk/nix-direnv-kit:0.2.0]
    writableAllowlist: [workspace, agent-home, tmp]
    egressAllowlist: [control-plane-inference, git-broker]
    resourceLimits: {cpu: "2", memory: 4Gi, timeout: 30m}
`

func manualCall(t *testing.T, app http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if body != nil {
		req = httptest.NewRequest(method, path, jsonBody(body))
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestPostgresManualGitBrokerAndSeparateCredential(t *testing.T) {
	db, _ := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	const r1 = "1111111111111111111111111111111111111111"
	var mu sync.Mutex
	var lastAuth string
	forgejo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastAuth = r.Header.Get("Authorization")
		mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/fixture/repo/info/refs":
			w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
			_, _ = w.Write([]byte("001e# service=git-upload-pack\n0000"))
		case r.Method == http.MethodPost && r.URL.Path == "/fixture/repo/git-upload-pack":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("PACK"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer forgejo.Close()
	cfg.ForgejoURL = forgejo.URL
	cfg.ForgejoAuthorization = "token service-fixture"
	fake := &fakeQueueSource{head: r1, revisions: map[string]map[string]string{
		r1: {"project.yaml": manualProjectManifest},
	}}
	app := newAPIWithQueueSource(db, cfg, fake)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody("manual-git-proj", forgejo.URL+"/fixture/repo", r1), cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create project = %d %s", rec.Code, rec.Body.String())
	}
	configureQueueModel(t, app, cookie, csrf, "manual-git-proj", "git-model", []string{"coding", "tool-use", "structured-output"})
	credential := adminCall(t, app, http.MethodPost, "/v1/projects/manual-git-proj/manual-credentials", map[string]string{"name": "operator"}, cookie, csrf)
	if credential.Code != http.StatusCreated {
		t.Fatalf("create credential = %d %s", credential.Code, credential.Body.String())
	}
	token := decodeObject(t, credential)["token"].(string)
	session := manualCall(t, app, http.MethodPost, "/v1/projects/manual-git-proj/manual-sessions", token, map[string]any{"revision": r1})
	if session.Code != http.StatusCreated {
		t.Fatalf("create session = %d %s", session.Code, session.Body.String())
	}
	sessionBody := decodeObject(t, session)
	sessionID := sessionBody["session"].(map[string]any)["id"].(string)
	gitToken := sessionBody["grants"].(map[string]any)["gitToken"].(string)

	// Allowed smart-HTTP read through the broker uses the server-held Forgejo credential.
	readReq := httptest.NewRequest(http.MethodGet, "/v1/manual-git/"+sessionID+"/fixture/repo/info/refs?service=git-upload-pack", nil)
	readReq.Header.Set("Authorization", "Bearer "+gitToken)
	readRec := httptest.NewRecorder()
	app.ServeHTTP(readRec, readReq)
	if readRec.Code != http.StatusOK || !strings.Contains(readRec.Body.String(), "git-upload-pack") {
		t.Fatalf("manual git read = %d %s", readRec.Code, readRec.Body.String())
	}
	mu.Lock()
	if lastAuth != "token service-fixture" {
		t.Fatalf("upstream forgejo authorization = %q", lastAuth)
	}
	mu.Unlock()
	// Wrong repository path and disallowed push ref are refused.
	wrongRepo := httptest.NewRequest(http.MethodGet, "/v1/manual-git/"+sessionID+"/fixture/other/info/refs?service=git-upload-pack", nil)
	wrongRepo.Header.Set("Authorization", "Bearer "+gitToken)
	wrongRec := httptest.NewRecorder()
	app.ServeHTTP(wrongRec, wrongRepo)
	if wrongRec.Code != http.StatusForbidden {
		t.Fatalf("wrong manual git repo = %d", wrongRec.Code)
	}
	badPush := httptest.NewRequest(http.MethodPost, "/v1/manual-git/"+sessionID+"/fixture/repo/git-receive-pack", strings.NewReader("0000"))
	badPush.Header.Set("Authorization", "Bearer "+gitToken)
	badPushRec := httptest.NewRecorder()
	app.ServeHTTP(badPushRec, badPush)
	if badPushRec.Code != http.StatusForbidden {
		t.Fatalf("disallowed manual git push = %d", badPushRec.Code)
	}

	// Separate manual connection with its own encrypted Forgejo credential is used by the broker.
	if rec := adminCall(t, app, http.MethodPut, "/v1/projects/manual-git-proj/manual-connection", map[string]any{"connectionMode": "reuse", "forgejoAuthorization": "token separate-manual-fixture"}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("put manual connection = %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodGet, "/v1/projects/manual-git-proj/manual-connection", nil, cookie, ""); rec.Code != http.StatusOK || decodeObject(t, rec)["hasForgejoCredential"] != true {
		t.Fatalf("get manual connection = %d %s", rec.Code, rec.Body.String())
	}
	session2 := manualCall(t, app, http.MethodPost, "/v1/projects/manual-git-proj/manual-sessions", token, map[string]any{"revision": r1})
	if session2.Code != http.StatusCreated {
		t.Fatalf("create second session = %d %s", session2.Code, session2.Body.String())
	}
	session2Body := decodeObject(t, session2)
	session2ID := session2Body["session"].(map[string]any)["id"].(string)
	gitToken2 := session2Body["grants"].(map[string]any)["gitToken"].(string)
	readReq2 := httptest.NewRequest(http.MethodGet, "/v1/manual-git/"+session2ID+"/fixture/repo/info/refs?service=git-upload-pack", nil)
	readReq2.Header.Set("Authorization", "Bearer "+gitToken2)
	readRec2 := httptest.NewRecorder()
	app.ServeHTTP(readRec2, readReq2)
	if readRec2.Code != http.StatusOK {
		t.Fatalf("second manual git read = %d %s", readRec2.Code, readRec2.Body.String())
	}
	mu.Lock()
	if lastAuth != "token separate-manual-fixture" {
		t.Fatalf("separate manual forgejo authorization = %q", lastAuth)
	}
	mu.Unlock()
}

func TestPostgresManualSessionsCredentialsConnectionBrokerageAndNonAuthorization(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	const r1 = "1111111111111111111111111111111111111111"
	fake := &fakeQueueSource{head: r1, revisions: map[string]map[string]string{
		r1: {"project.yaml": manualProjectManifest},
	}}
	var upstreamAuthorization string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamAuthorization = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("data: {\"choices\":[]}\n\ndata: [DONE]\n\n"))
	}))
	defer upstream.Close()
	app := newAPIWithQueueSource(db, cfg, fake)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key status %d: %s", rec.Code, rec.Body.String())
	}
	for _, id := range []string{"manual-proj", "manual-other"} {
		if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody(id, "https://example.invalid/fixture/"+id, r1), cookie, csrf); rec.Code != http.StatusCreated {
			t.Fatalf("create %s status %d: %s", id, rec.Code, rec.Body.String())
		}
	}
	configureQueueModel(t, app, cookie, csrf, "manual-proj", "manual-model", []string{"coding", "tool-use", "structured-output"})
	configureQueueModel(t, app, cookie, csrf, "manual-other", "manual-other-model", []string{"coding", "tool-use", "structured-output"})

	// Admin creates a project-scoped manual credential; token is returned once and stored hashed.
	created := adminCall(t, app, http.MethodPost, "/v1/projects/manual-proj/manual-credentials", map[string]string{"name": "operator-a"}, cookie, csrf)
	if created.Code != http.StatusCreated {
		t.Fatalf("create credential status %d: %s", created.Code, created.Body.String())
	}
	credentialBody := decodeObject(t, created)
	credentialID := credentialBody["id"].(string)
	token := credentialBody["token"].(string)
	if len(token) != 64 {
		t.Fatalf("credential token length = %d", len(token))
	}
	expectedHash := sha256.Sum256([]byte(token))
	var storedHash []byte
	if err := db.QueryRow(ctx, `SELECT token_hash FROM manual_credentials WHERE id=$1`, credentialID).Scan(&storedHash); err != nil || hex.EncodeToString(storedHash) != hex.EncodeToString(expectedHash[:]) {
		t.Fatalf("credential hash mismatch err=%v", err)
	}
	listCreds := adminCall(t, app, http.MethodGet, "/v1/projects/manual-proj/manual-credentials", nil, cookie, "")
	if listCreds.Code != http.StatusOK || strings.Contains(listCreds.Body.String(), token) {
		t.Fatalf("credential list leaked token or failed: %d %s", listCreds.Code, listCreds.Body.String())
	}

	// Default connection selection reuses worker connections.
	if rec := adminCall(t, app, http.MethodGet, "/v1/projects/manual-proj/manual-connection", nil, cookie, ""); rec.Code != http.StatusOK || decodeObject(t, rec)["connectionMode"] != "reuse" {
		t.Fatalf("default connection mode = %d %s", rec.Code, rec.Body.String())
	}

	// Create manual session: resolves profile at exact revision and brokers short-lived grants.
	createSession := manualCall(t, app, http.MethodPost, "/v1/projects/manual-proj/manual-sessions", token, map[string]any{"revision": r1, "title": "spec work"})
	if createSession.Code != http.StatusCreated {
		t.Fatalf("create session status %d: %s", createSession.Code, createSession.Body.String())
	}
	if strings.Contains(createSession.Body.String(), "queue-provider-key") || strings.Contains(createSession.Body.String(), "manual-upstream-secret-key") {
		t.Fatalf("session response leaked a long-lived credential: %s", createSession.Body.String())
	}
	sessionBody := decodeObject(t, createSession)
	session := sessionBody["session"].(map[string]any)
	sessionID := session["id"].(string)
	if session["providerId"] != "queue-provider" || session["modelId"] != "manual-model" || session["state"] != "created" {
		t.Fatalf("unexpected session resolution: %v", session)
	}
	profile := sessionBody["profile"].(map[string]any)
	manifestHash := sha256.Sum256([]byte(manualProjectManifest))
	if profile["revision"] != hex.EncodeToString(manifestHash[:]) {
		t.Fatalf("profile revision mismatch: %v", profile["revision"])
	}
	grants := sessionBody["grants"].(map[string]any)
	if len(grants["inferenceToken"].(string)) != 64 || len(grants["gitToken"].(string)) != 64 || grants["gitBranch"] != "manual/"+sessionID || !strings.Contains(grants["gitURL"].(string), "/v1/manual-git/"+sessionID+"/fixture/manual-proj") {
		t.Fatalf("unexpected grants: %v", grants)
	}
	badGit := httptest.NewRequest(http.MethodGet, "/v1/manual-git/"+sessionID+"/fixture/manual-proj/info/refs?service=git-upload-pack", nil)
	badGit.Header.Set("Authorization", "Bearer "+strings.Repeat("0", 64))
	badGitRec := httptest.NewRecorder()
	app.ServeHTTP(badGitRec, badGit)
	if badGitRec.Code != http.StatusForbidden {
		t.Fatalf("bad manual git grant = %d", badGitRec.Code)
	}

	// Cross-project and privileged use are rejected without state change.
	if rec := manualCall(t, app, http.MethodPost, "/v1/projects/manual-other/manual-sessions", token, map[string]any{"revision": r1}); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-project create = %d %s", rec.Code, rec.Body.String())
	}
	if rec := manualCall(t, app, http.MethodPost, "/v1/approvals", token, map[string]any{"jobId": "x", "reviewedCommit": r1, "actorRef": "agent", "source": "api-human", "evidence": map[string]any{}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("manual credential used for approval = %d %s", rec.Code, rec.Body.String())
	}
	if rec := manualCall(t, app, http.MethodPost, "/v1/jobs/x/merge", token, map[string]any{}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("manual credential used for merge = %d %s", rec.Code, rec.Body.String())
	}

	// Report sandbox event and session state; manual evidence never creates task/approval state.
	if rec := manualCall(t, app, http.MethodPost, "/v1/manual-sessions/"+sessionID+"/events", token, map[string]any{"kind": "sandbox", "message": "launched", "sandboxId": "sbx-manual-1", "transition": "running", "result": map[string]any{"secret": "must-not-persist", "exitStatus": 0}}); rec.Code != http.StatusCreated || decodeObject(t, rec)["manualEvidenceOnly"] != true {
		t.Fatalf("report event = %d %s", rec.Code, rec.Body.String())
	}
	var jobsCount, attemptsCount, approvalsCount int
	if err := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM jobs),(SELECT count(*) FROM attempts),(SELECT count(*) FROM approvals)`).Scan(&jobsCount, &attemptsCount, &approvalsCount); err != nil || jobsCount != 0 || attemptsCount != 0 || approvalsCount != 0 {
		t.Fatalf("manual session mutated automated state: jobs=%d attempts=%d approvals=%d err=%v", jobsCount, attemptsCount, approvalsCount, err)
	}
	var payloadText string
	if err := db.QueryRow(ctx, `SELECT redacted_payload::text FROM manual_session_events WHERE session_id=$1 AND kind='sandbox'`, sessionID).Scan(&payloadText); err != nil || strings.Contains(payloadText, "must-not-persist") {
		t.Fatalf("manual event payload not bounded: %s err=%v", payloadText, err)
	}
	inspect := manualCall(t, app, http.MethodGet, "/v1/manual-sessions/"+sessionID, token, nil)
	if inspect.Code != http.StatusOK || !strings.Contains(inspect.Body.String(), "sbx-manual-1") || !strings.Contains(inspect.Body.String(), "manualEvidenceOnly") && !strings.Contains(inspect.Body.String(), "events") {
		t.Fatalf("inspect session = %d %s", inspect.Code, inspect.Body.String())
	}
	listSessions := manualCall(t, app, http.MethodGet, "/v1/projects/manual-proj/manual-sessions", token, nil)
	if listSessions.Code != http.StatusOK || !strings.Contains(listSessions.Body.String(), sessionID) {
		t.Fatalf("list sessions = %d %s", listSessions.Code, listSessions.Body.String())
	}

	// Resume issues a fresh short-lived grant.
	resumed := manualCall(t, app, http.MethodPost, "/v1/manual-sessions/"+sessionID+"/resume", token, map[string]any{"sandboxId": "sbx-manual-1"})
	if resumed.Code != http.StatusOK || decodeObject(t, resumed)["session"].(map[string]any)["state"] != "resumed" {
		t.Fatalf("resume session = %d %s", resumed.Code, resumed.Body.String())
	}
	firstGrantToken := grants["inferenceToken"].(string)
	resumedToken := decodeObject(t, resumed)["grants"].(map[string]any)["inferenceToken"].(string)
	if resumedToken == firstGrantToken {
		t.Fatal("resume did not rotate the short-lived inference grant")
	}

	// Terminate cleans up and reports status; terminated sessions cannot resume.
	stopped := manualCall(t, app, http.MethodPost, "/v1/manual-sessions/"+sessionID+"/stop", token, map[string]any{"cleanupStatus": "cleanup_ok"})
	if stopped.Code != http.StatusOK || decodeObject(t, stopped)["session"].(map[string]any)["state"] != "terminated" {
		t.Fatalf("stop session = %d %s", stopped.Code, stopped.Body.String())
	}
	if rec := manualCall(t, app, http.MethodPost, "/v1/manual-sessions/"+sessionID+"/resume", token, map[string]any{}); rec.Code != http.StatusConflict {
		t.Fatalf("resume terminated session = %d %s", rec.Code, rec.Body.String())
	}

	// Rotate invalidates the old credential immediately; revoke invalidates the new one.
	rotated := adminCall(t, app, http.MethodPost, "/v1/manual-credentials/"+credentialID+"/rotate", map[string]string{}, cookie, csrf)
	if rotated.Code != http.StatusOK {
		t.Fatalf("rotate credential = %d %s", rotated.Code, rotated.Body.String())
	}
	newToken := decodeObject(t, rotated)["token"].(string)
	if rec := manualCall(t, app, http.MethodGet, "/v1/projects/manual-proj/manual-sessions", token, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old credential still authorized after rotate = %d", rec.Code)
	}
	if rec := manualCall(t, app, http.MethodGet, "/v1/projects/manual-proj/manual-sessions", newToken, nil); rec.Code != http.StatusOK {
		t.Fatalf("rotated credential rejected = %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/manual-credentials/"+credentialID+"/revoke", map[string]string{}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("revoke credential = %d %s", rec.Code, rec.Body.String())
	}
	if rec := manualCall(t, app, http.MethodGet, "/v1/projects/manual-proj/manual-sessions", newToken, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked credential authorized = %d", rec.Code)
	}
	var auditRows int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM manual_audit WHERE action IN ('credential.create','credential.rotate','credential.revoke','session.create','session.resume','session.terminate')`).Scan(&auditRows); err != nil || auditRows < 6 {
		t.Fatalf("manual audit rows = %d err=%v", auditRows, err)
	}
	page := adminCall(t, app, http.MethodGet, "/console", nil, cookie, "")
	script := adminCall(t, app, http.MethodGet, "/assets/console.js", nil, cookie, "")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Manual development") || !strings.Contains(page.Body.String(), "create-manual-credential") || !strings.Contains(page.Body.String(), "save-manual-connection") || script.Code != http.StatusOK || !strings.Contains(script.Body.String(), "create-manual-credential") {
		t.Fatalf("console manual development UI missing: page=%d script=%d", page.Code, script.Code)
	}

	// Separate manual connections use their own provider/model and broker inference safely.
	upstreamProvider := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "manual-upstream", "baseUrl": upstream.URL, "apiKey": "manual-upstream-secret-key", "enabled": true}, cookie, csrf)
	if upstreamProvider.Code != http.StatusCreated {
		t.Fatalf("create manual upstream provider = %d %s", upstreamProvider.Code, upstreamProvider.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/models", map[string]any{"id": "manual-sep-model", "providerId": "manual-upstream", "modelSlug": "sep-slug", "enabled": true, "capabilities": []string{"coding", "tool-use", "structured-output"}}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create manual model = %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPut, "/v1/projects/manual-proj/manual-connection", map[string]any{"connectionMode": "separate", "providerId": "manual-upstream", "modelId": "missing-model"}, cookie, csrf); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid separate connection = %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPut, "/v1/projects/manual-proj/manual-connection", map[string]any{"connectionMode": "separate", "providerId": "manual-upstream", "modelId": "manual-sep-model"}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("put separate connection = %d %s", rec.Code, rec.Body.String())
	}
	created2 := adminCall(t, app, http.MethodPost, "/v1/projects/manual-proj/manual-credentials", map[string]string{"name": "operator-b"}, cookie, csrf)
	if created2.Code != http.StatusCreated {
		t.Fatalf("second credential = %d %s", created2.Code, created2.Body.String())
	}
	credential2 := decodeObject(t, created2)["token"].(string)
	session2 := manualCall(t, app, http.MethodPost, "/v1/projects/manual-proj/manual-sessions", credential2, map[string]any{"revision": r1})
	if session2.Code != http.StatusCreated {
		t.Fatalf("separate session = %d %s", session2.Code, session2.Body.String())
	}
	session2Body := decodeObject(t, session2)
	session2View := session2Body["session"].(map[string]any)
	if session2View["providerId"] != "manual-upstream" || session2View["modelId"] != "manual-sep-model" || session2View["modelSlug"] != "sep-slug" {
		t.Fatalf("separate connection resolution = %v", session2View)
	}
	// Use the short-lived grant against the manual inference proxy; upstream key stays server-side.
	grantToken := session2Body["grants"].(map[string]any)["inferenceToken"].(string)
	session2ID := session2View["id"].(string)
	inference := httptest.NewRequest(http.MethodPost, "/v1/manual-inference/"+session2ID+"/chat/completions", strings.NewReader(`{"messages":[{"role":"user","content":"hi"}]}`))
	inference.Header.Set("Content-Type", "application/json")
	inference.Header.Set("Authorization", "Bearer "+grantToken)
	inferenceRec := httptest.NewRecorder()
	app.ServeHTTP(inferenceRec, inference)
	if inferenceRec.Code != http.StatusOK || !strings.Contains(inferenceRec.Body.String(), "data:") {
		t.Fatalf("manual inference proxy = %d %s", inferenceRec.Code, inferenceRec.Body.String())
	}
	if upstreamAuthorization != "Bearer manual-upstream-secret-key" {
		t.Fatalf("upstream authorization = %q", upstreamAuthorization)
	}
	badInference := httptest.NewRequest(http.MethodPost, "/v1/manual-inference/"+session2ID+"/chat/completions", strings.NewReader(`{"messages":[]}`))
	badInference.Header.Set("Content-Type", "application/json")
	badInference.Header.Set("Authorization", "Bearer "+strings.Repeat("0", 64))
	badRec := httptest.NewRecorder()
	app.ServeHTTP(badRec, badInference)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("bad manual inference grant = %d", badRec.Code)
	}
	_ = json.Valid
}
