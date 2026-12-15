package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
	"github.com/spanditime/agent-platform/internal/worker/runtime"
)

func TestPostgresBootstrapAndFencing(t *testing.T) {
	url := os.Getenv("AP_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	db, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var proxyCalled atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyCalled.Store(true)
		if r.Header.Get("Authorization") != "Bearer fixture-access" {
			t.Errorf("wrong upstream credential")
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["model"] != "gpt-fixture" || body["store"] != false || body["stream"] != true {
			t.Errorf("invalid forwarded body: %v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"response.completed\"}\n\n"))
	}))
	defer upstream.Close()
	cfg := config.ControlPlane{AdminToken: "admin", IntegrationToken: "integration", ChatGPTCredentialKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)), ChatGPTInferenceURL: upstream.URL, ForgejoURL: "https://example.invalid", ForgejoAuthorization: "token fixture", ForgejoCommitName: "Fixture Service", ForgejoCommitEmail: "service@example.invalid"}
	app := newAPI(db, cfg)
	call := func(method, path, token string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var data []byte
		if body != nil {
			data, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	const sha = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if got := call("POST", "/v1/projects", "worker", projectInput{ID: "fixture", RepositoryURL: "https://example.invalid/fixture/repo", CredentialRef: "fixture", StableBranch: "main", SourceRevision: sha}).Code; got != 401 {
		t.Fatalf("unauthorized project status %d", got)
	}
	if got := call("POST", "/v1/projects", "admin", projectInput{ID: "fixture", RepositoryURL: "https://example.invalid/fixture/repo", CredentialRef: "fixture", StableBranch: "main", SourceRevision: sha}).Code; got != 201 {
		t.Fatalf("create project status %d", got)
	}
	def := json.RawMessage(`{"id":"bootstrap","revision":1,"projectId":"fixture","workloadKind":"development"}`)
	if got := call("POST", "/v1/projects/fixture/tasks", "admin", taskInput{ID: "bootstrap", Revision: 1, SourceCommit: sha, Bootstrap: false, Definition: def}).Code; got != 400 {
		t.Fatalf("unmarked task status %d", got)
	}
	resp := call("POST", "/v1/projects/fixture/tasks", "admin", taskInput{ID: "bootstrap", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: def})
	if resp.Code != 201 {
		t.Fatalf("create task status %d: %s", resp.Code, resp.Body.String())
	}
	for _, invalid := range []json.RawMessage{
		json.RawMessage(`{"id":"bad-task","revision":1,"projectId":"fixture","workloadKind":"unknown"}`),
		json.RawMessage(`{"id":"bad-task","revision":1,"projectId":"fixture","workloadKind":"development","runtime":{"modelId":"fixture-model"}}`),
	} {
		if got := call("POST", "/v1/projects/fixture/tasks", "admin", taskInput{ID: "bad-task", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: invalid}).Code; got != 400 {
			t.Fatalf("invalid task definition status %d", got)
		}
	}
	if got := call("POST", "/v1/models", "admin", modelInput{ID: "fixture-model", ModelSlug: "gpt-fixture", Enabled: true}); got.Code != 201 {
		t.Fatalf("model status %d: %s", got.Code, got.Body.String())
	}
	if got := call("PUT", "/v1/projects/fixture/models/development", "admin", map[string]string{"modelId": "fixture-model"}); got.Code != 200 {
		t.Fatalf("mapping status %d: %s", got.Code, got.Body.String())
	}
	if got := call("PUT", "/v1/projects/fixture/models/development", "worker", map[string]string{"modelId": "fixture-model"}).Code; got != 401 {
		t.Fatalf("unauthorized mapping update status %d", got)
	}
	if got := call("PUT", "/v1/projects/fixture/models/unknown", "admin", map[string]string{"modelId": "fixture-model"}).Code; got != 400 {
		t.Fatalf("unknown workload mapping status %d", got)
	}
	if got := call("POST", "/v1/projects", "admin", projectInput{ID: "second-project", RepositoryURL: "https://example.invalid/fixture/second", CredentialRef: "fixture", StableBranch: "main", SourceRevision: sha}).Code; got != 201 {
		t.Fatalf("second project status %d", got)
	}
	if got := call("POST", "/v1/models", "admin", modelInput{ID: "second-model", ModelSlug: "gpt-other", Enabled: true}).Code; got != 201 {
		t.Fatalf("second model status %d", got)
	}
	if got := call("PUT", "/v1/models/second-model", "worker", map[string]any{"modelSlug": "gpt-bad", "enabled": true}).Code; got != 401 {
		t.Fatalf("unauthorized model update status %d", got)
	}
	if got := call("PUT", "/v1/models/second-model", "admin", map[string]any{"modelSlug": "gpt-updated", "enabled": false}); got.Code != 200 || !strings.Contains(got.Body.String(), `"revision":2`) {
		t.Fatalf("model disable/revision status %d: %s", got.Code, got.Body.String())
	}
	if got := call("GET", "/v1/models", "admin", nil); got.Code != 200 || !strings.Contains(got.Body.String(), `"modelSlug":"gpt-updated"`) || !strings.Contains(got.Body.String(), `"enabled":false`) {
		t.Fatalf("model status read %d: %s", got.Code, got.Body.String())
	}
	if got := call("PUT", "/v1/projects/second-project/models/development", "admin", map[string]string{"modelId": "second-model"}).Code; got != 400 {
		t.Fatalf("disabled second model mapping status %d", got)
	}
	if got := call("PUT", "/v1/models/second-model", "admin", map[string]any{"modelSlug": "gpt-updated", "enabled": true}).Code; got != 200 {
		t.Fatalf("second model enable status %d", got)
	}
	if got := call("PUT", "/v1/projects/second-project/models/development", "admin", map[string]string{"modelId": "second-model"}).Code; got != 200 {
		t.Fatalf("second project mapping status %d", got)
	}
	if got := call("GET", "/v1/projects/second-project/models", "admin", nil); got.Code != 200 || !strings.Contains(got.Body.String(), `"modelId":"second-model"`) {
		t.Fatalf("second project mapping read %d: %s", got.Code, got.Body.String())
	}
	if got := call("PUT", "/v1/models/second-model", "admin", map[string]any{"modelSlug": "gpt-updated", "enabled": false}).Code; got != 200 {
		t.Fatalf("second model disable status %d", got)
	}
	if got := call("PUT", "/v1/projects/fixture/models/development", "admin", map[string]string{"modelId": "fixture-model"}); got.Code != 200 || !strings.Contains(got.Body.String(), `"revision":2`) {
		t.Fatalf("mapping revision update %d: %s", got.Code, got.Body.String())
	}
	sealed, err := (&api{cfg: cfg}).sealTokens(chatGPTTokens{AccessToken: "fixture-access", RefreshToken: "fixture-refresh", IDToken: "fixture-id", Scope: chatGPTScope, ExpiresIn: 3600})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(context.Background(), `INSERT INTO chatgpt_connections(id,client_id,host_id,subject,email,scopes,token_ciphertext,expires_at,revision) VALUES('default','oaiapp_fixture','urn:uuid:fixture','subject','fixture@example.invalid',ARRAY['chatgpt.tokens.use.direct'],$1,now()+interval '1 hour',1)`, sealed); err != nil {
		t.Fatal(err)
	}
	if got := call("POST", "/v1/workers", "worker", map[string]string{"id": "forged-worker"}).Code; got != 401 {
		t.Fatalf("unauthorized worker creation status %d", got)
	}
	if got := call("POST", "/v1/workers", "admin", map[string]string{"id": "not-a-uuid"}).Code; got != 400 {
		t.Fatalf("invalid worker UUID status %d", got)
	}
	created := call("POST", "/v1/workers", "admin", map[string]string{})
	if created.Code != 201 {
		t.Fatalf("create worker status %d: %s", created.Code, created.Body.String())
	}
	var createdWorker struct {
		ID          string `json:"id"`
		State       string `json:"state"`
		WorkerToken string `json:"workerToken"`
	}
	if err = json.Unmarshal(created.Body.Bytes(), &createdWorker); err != nil {
		t.Fatal(err)
	}
	workerOne := createdWorker.ID
	if !workerUUID.MatchString(workerOne) || createdWorker.State != "pending" || len(createdWorker.WorkerToken) != 64 {
		t.Fatalf("invalid created worker response: %s", created.Body.String())
	}
	if got := call("POST", "/v1/workers", "admin", map[string]string{"id": workerOne}).Code; got != 409 {
		t.Fatalf("duplicate worker UUID status %d", got)
	}
	workerToken := createdWorker.WorkerToken
	registerBody := func(capabilities any) map[string]any {
		return map[string]any{"capabilities": capabilities}
	}
	validCapabilities := map[string]string{"runtime": "opencode", "profile": "disposable-fixture", "environment": "nix-flake"}
	if got := call("POST", "/v1/workers/"+workerOne+"/register", strings.Repeat("0", 64), registerBody(validCapabilities)).Code; got != 401 {
		t.Fatalf("invalid worker token registration status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/register", workerToken, registerBody(map[string]string{"runtime": "unknown", "profile": "disposable-fixture", "environment": "nix-flake"})).Code; got != 400 {
		t.Fatalf("unsupported capability status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/register", workerToken, map[string]any{"capabilities": map[string]any{"runtime": "opencode", "profile": "disposable-fixture", "environment": "nix-flake", "extra": true}}).Code; got != 400 {
		t.Fatalf("malformed capability status %d", got)
	}
	registered := call("POST", "/v1/workers/"+workerOne+"/register", workerToken, registerBody(validCapabilities))
	if registered.Code != 200 || !strings.Contains(registered.Body.String(), `"state":"pending"`) {
		t.Fatalf("pending registration status %d: %s", registered.Code, registered.Body.String())
	}
	repeated := call("POST", "/v1/workers/"+workerOne+"/register", workerToken, registerBody(validCapabilities))
	if repeated.Code != 200 || !strings.Contains(repeated.Body.String(), `"state":"pending"`) {
		t.Fatalf("idempotent registration status %d: %s", repeated.Code, repeated.Body.String())
	}
	if got := call("GET", "/v1/workers/"+workerOne+"/state", workerToken, nil).Code; got != 200 {
		t.Fatalf("pending state status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/claim", workerToken, nil).Code; got != 409 {
		t.Fatalf("pending worker claim status %d", got)
	}
	var pendingAttempts int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM attempts WHERE worker_id=$1`, workerOne).Scan(&pendingAttempts); err != nil || pendingAttempts != 0 {
		t.Fatalf("pending worker created attempt: count=%d err=%v", pendingAttempts, err)
	}
	if got := call("POST", "/v1/workers/22222222-2222-4222-8222-222222222222/register", workerToken, registerBody(validCapabilities)).Code; got != 403 {
		t.Fatalf("wrong worker UUID registration status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/active", "admin", nil).Code; got != 200 {
		t.Fatalf("activate pending worker status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/register", workerToken, registerBody(validCapabilities)).Code; got != 200 {
		t.Fatalf("active registration status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/register", workerToken, registerBody(map[string]string{"runtime": "unknown", "profile": "disposable-fixture", "environment": "nix-flake"})).Code; got != 400 {
		t.Fatalf("unsupported active capability status %d", got)
	}
	workerDetail := call("GET", "/v1/workers/"+workerOne, "admin", nil)
	if workerDetail.Code != 200 || !strings.Contains(workerDetail.Body.String(), `"runtime":"opencode"`) || strings.Contains(workerDetail.Body.String(), workerToken) || strings.Contains(workerDetail.Body.String(), "token_hash") {
		t.Fatalf("unsafe worker detail: %d %s", workerDetail.Code, workerDetail.Body.String())
	}
	var storedHash []byte
	if err := db.QueryRow(context.Background(), `SELECT token_hash FROM workers WHERE id=$1`, workerOne).Scan(&storedHash); err != nil || len(storedHash) == 0 || string(storedHash) == workerToken {
		t.Fatalf("worker token hash missing or stored plaintext: len=%d err=%v", len(storedHash), err)
	}
	var auditText string
	if err := db.QueryRow(context.Background(), `SELECT coalesce(string_agg(actor||'|'||action||'|'||coalesce(target,''), ''), '') FROM admin_audit`).Scan(&auditText); err != nil || strings.Contains(auditText, workerToken) {
		t.Fatalf("worker token leaked into audit trail: %v", err)
	}
	workerList := call("GET", "/v1/workers", "admin", nil)
	workerHashHex := fmt.Sprintf("%x", storedHash)
	if workerList.Code != 200 || strings.Contains(workerList.Body.String(), workerToken) || strings.Contains(workerList.Body.String(), workerHashHex) || strings.Contains(workerList.Body.String(), "token_hash") {
		t.Fatalf("unsafe worker list: %d %s", workerList.Code, workerList.Body.String())
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/active", "worker", nil).Code; got != 401 {
		t.Fatalf("unauthorized worker activation status %d", got)
	}
	if got := call("POST", "/v1/workers/22222222-2222-4222-8222-222222222222/claim", workerToken, nil).Code; got != 403 {
		t.Fatalf("cross-worker claim status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/claim", "worker", nil).Code; got != 401 {
		t.Fatalf("legacy shared token claim status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/paused", "admin", nil).Code; got != 200 {
		t.Fatalf("pause status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/claim", workerToken, nil).Code; got != 409 {
		t.Fatalf("paused claim status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/active", "admin", nil).Code; got != 200 {
		t.Fatalf("resume status %d", got)
	}
	if _, err := db.Exec(context.Background(), `UPDATE chatgpt_connections SET connected=false WHERE id='default'`); err != nil {
		t.Fatal(err)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/claim", workerToken, nil).Code; got != 409 {
		t.Fatalf("unconnected provider claim status %d", got)
	}
	if _, err := db.Exec(context.Background(), `UPDATE chatgpt_connections SET connected=true WHERE id='default'`); err != nil {
		t.Fatal(err)
	}
	resp = call("POST", "/v1/workers/"+workerOne+"/claim", workerToken, nil)
	if resp.Code != 200 {
		t.Fatalf("claim status %d: %s", resp.Code, resp.Body.String())
	}
	var claim struct {
		JobID          string `json:"jobId"`
		AttemptID      string `json:"attemptId"`
		FencingToken   int64  `json:"fencingToken"`
		InferenceToken string `json:"inferenceToken"`
		GitURL         string `json:"gitURL"`
		GitToken       string `json:"gitToken"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &claim); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(resp.Body.String(), "fixture-access") {
		t.Fatal("claim leaked ChatGPT access token")
	}
	if claim.GitURL == "" || len(claim.GitToken) != 64 || strings.Contains(resp.Body.String(), "token fixture") {
		t.Fatal("claim missing bounded Git grant or leaked service credential")
	}
	gitRequest := func(path, grant, identity string) int {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+grant)
		r.Header.Set("X-Agent-Worker", identity)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Code
	}
	gitPath := strings.TrimPrefix(claim.GitURL, "http://127.0.0.1:8080") + "/info/refs?service=git-upload-pack"
	if got := gitRequest(gitPath, claim.GitToken, strings.Repeat("0", 64)); got != 403 {
		t.Fatalf("wrong worker Git grant status %d", got)
	}
	if got := gitRequest(strings.Replace(gitPath, "/fixture/repo", "/fixture/other", 1), claim.GitToken, workerToken); got != 403 {
		t.Fatalf("wrong repository Git grant status %d", got)
	}
	push := httptest.NewRequest("POST", strings.TrimPrefix(claim.GitURL, "http://127.0.0.1:8080")+"/git-receive-pack", strings.NewReader("0000"))
	push.Header.Set("Authorization", "Bearer "+claim.GitToken)
	push.Header.Set("X-Agent-Worker", workerToken)
	pushResponse := httptest.NewRecorder()
	app.ServeHTTP(pushResponse, push)
	if pushResponse.Code != 403 {
		t.Fatalf("unscoped Git push status %d", pushResponse.Code)
	}
	var mappingRevision int64
	if err := db.QueryRow(context.Background(), `SELECT mapping_revision FROM attempts WHERE id=$1`, claim.AttemptID).Scan(&mappingRevision); err != nil || mappingRevision != 2 {
		t.Fatalf("claim did not pin updated mapping revision: %d %v", mappingRevision, err)
	}
	otherCreated := call("POST", "/v1/workers", "admin", map[string]string{})
	if otherCreated.Code != 201 {
		t.Fatalf("second worker creation status %d", otherCreated.Code)
	}
	var otherWorker struct {
		ID          string `json:"id"`
		WorkerToken string `json:"workerToken"`
	}
	if err := json.Unmarshal(otherCreated.Body.Bytes(), &otherWorker); err != nil {
		t.Fatal(err)
	}
	workerTwo := otherWorker.ID
	otherRegistered := call("POST", "/v1/workers/"+workerTwo+"/register", otherWorker.WorkerToken, registerBody(validCapabilities))
	if otherRegistered.Code != 200 {
		t.Fatalf("second worker registration status %d: %s", otherRegistered.Code, otherRegistered.Body.String())
	}
	if got := call("POST", "/v1/workers/"+workerTwo+"/active", "admin", nil).Code; got != 200 {
		t.Fatalf("second worker activation status %d", got)
	}
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/heartbeat", otherWorker.WorkerToken, leaseInput{FencingToken: claim.FencingToken}).Code; got != 409 {
		t.Fatalf("cross-worker heartbeat status %d", got)
	}
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", otherWorker.WorkerToken, completeInput{FencingToken: claim.FencingToken, Result: json.RawMessage(`{}`)}).Code; got != 409 {
		t.Fatalf("cross-worker completion status %d", got)
	}
	if got := call("POST", "/v1/inference/"+claim.AttemptID+"/responses", claim.InferenceToken, map[string]any{"model": "other", "store": true, "stream": false, "input": "test"}); got.Code != 200 {
		t.Fatalf("inference proxy status %d: %s", got.Code, got.Body.String())
	}
	if !proxyCalled.Load() {
		t.Fatal("inference was not proxied")
	}
	if got := call("POST", "/v1/inference/"+claim.AttemptID+"/responses", "invalid", map[string]any{"input": "test"}); got.Code != 401 {
		t.Fatalf("invalid inference token status %d", got.Code)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/claim", workerToken, nil).Code; got != 204 {
		t.Fatalf("duplicate claim status %d", got)
	}
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", workerToken, completeInput{FencingToken: claim.FencingToken + 1, Result: json.RawMessage(`{}`)}).Code; got != 409 {
		t.Fatalf("stale token status %d", got)
	}
	_, err = db.Exec(context.Background(), `UPDATE leases SET expires_at=now()-interval '1 second' WHERE attempt_id=$1`, claim.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	if got := gitRequest(gitPath, claim.GitToken, workerToken); got != 403 {
		t.Fatalf("expired Git grant status %d", got)
	}
	// Recreate the API handler to exercise recovery from persisted database state.
	app = newAPI(db, cfg)
	var persistedModel string
	var persistedModelRevision, persistedMappingRevision, persistedConnectionRevision int64
	if err := db.QueryRow(context.Background(), `SELECT model_slug,model_revision,mapping_revision,connection_revision FROM attempts WHERE id=$1`, claim.AttemptID).Scan(&persistedModel, &persistedModelRevision, &persistedMappingRevision, &persistedConnectionRevision); err != nil || persistedModel != "gpt-fixture" || persistedModelRevision != 1 || persistedMappingRevision != 2 || persistedConnectionRevision != 1 {
		t.Fatalf("pinned attempt resolution after restart: model=%s revisions=%d/%d/%d err=%v", persistedModel, persistedModelRevision, persistedMappingRevision, persistedConnectionRevision, err)
	}
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", workerToken, completeInput{FencingToken: claim.FencingToken, Result: json.RawMessage(`{}`)}).Code; got != 409 {
		t.Fatalf("expired completion status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/claim", workerToken, nil).Code; got != 204 {
		t.Fatalf("reconciliation claim status %d", got)
	}
	var state string
	if err := db.QueryRow(context.Background(), `SELECT execution_state FROM jobs WHERE id=$1`, claim.JobID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "stale" {
		t.Fatalf("job state %s", state)
	}
	if got := call("POST", "/v1/approvals", "worker", approvalInput{JobID: claim.JobID, ReviewedCommit: sha, ActorRef: "human", Source: "api-human", Evidence: json.RawMessage(`{}`)}).Code; got != 401 {
		t.Fatalf("worker approval status %d", got)
	}
	if got := call("POST", "/v1/approvals", "admin", approvalInput{JobID: claim.JobID, ReviewedCommit: sha, ActorRef: "human", Source: "api-human", Evidence: json.RawMessage(`{}`)}).Code; got != 201 {
		t.Fatalf("admin approval status %d", got)
	}
	if got := call("GET", "/v1/tasks/bootstrap", "admin", nil); got.Code != 200 || !strings.Contains(got.Body.String(), sha) {
		t.Fatalf("task revision missing: %d %s", got.Code, got.Body.String())
	}
	if got := call("GET", "/v1/approvals?jobId="+claim.JobID, "admin", nil); got.Code != 200 || !strings.Contains(got.Body.String(), sha) {
		t.Fatalf("approval revision missing: %d %s", got.Code, got.Body.String())
	}
	second := json.RawMessage(`{"id":"bootstrap-two","revision":1,"projectId":"fixture","workloadKind":"development"}`)
	if got := call("POST", "/v1/projects/fixture/tasks", "admin", taskInput{ID: "bootstrap-two", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: second}); got.Code != 201 {
		t.Fatalf("second task status %d: %s", got.Code, got.Body.String())
	}
	resp = call("POST", "/v1/workers/"+workerOne+"/claim", workerToken, nil)
	if resp.Code != 200 {
		t.Fatalf("second claim status %d: %s", resp.Code, resp.Body.String())
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &claim); err != nil {
		t.Fatal(err)
	}
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/heartbeat", workerToken, leaseInput{FencingToken: claim.FencingToken}).Code; got != 200 {
		t.Fatalf("heartbeat status %d", got)
	}
	fake, err := (runtime.FakeRunner{}).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	fakeResult, err := json.Marshal(fake)
	if err != nil {
		t.Fatal(err)
	}
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", workerToken, completeInput{FencingToken: claim.FencingToken, Result: fakeResult}).Code; got != 200 {
		t.Fatalf("completion status %d", got)
	}
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", workerToken, completeInput{FencingToken: claim.FencingToken, Result: fakeResult}).Code; got != 409 {
		t.Fatalf("duplicate completion status %d", got)
	}
	third := json.RawMessage(`{"id":"bootstrap-three","revision":1,"projectId":"fixture","workloadKind":"development"}`)
	if got := call("POST", "/v1/projects/fixture/tasks", "admin", taskInput{ID: "bootstrap-three", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: third}); got.Code != 201 {
		t.Fatalf("third task status %d", got.Code)
	}
	results := make([]int, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = call("POST", "/v1/workers/"+workerOne+"/claim", workerToken, nil).Code
		}(i)
	}
	wg.Wait()
	if !((results[0] == 200 && results[1] == 204) || (results[0] == 204 && results[1] == 200)) {
		t.Fatalf("concurrent claims %v", results)
	}
	rotated := call("POST", "/v1/workers/"+workerOne+"/rotate", "admin", nil)
	if rotated.Code != 200 {
		t.Fatalf("rotate status %d", rotated.Code)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/claim", workerToken, nil).Code; got != 401 {
		t.Fatalf("old worker token status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/register", workerToken, registerBody(validCapabilities)).Code; got != 401 {
		t.Fatalf("old worker token registration status %d", got)
	}
	if got := call("GET", "/v1/workers/"+workerOne+"/state", workerToken, nil).Code; got != 401 {
		t.Fatalf("old worker token state status %d", got)
	}
	var replacement struct {
		WorkerToken string `json:"workerToken"`
	}
	if err := json.Unmarshal(rotated.Body.Bytes(), &replacement); err != nil {
		t.Fatal(err)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/revoked", "admin", nil).Code; got != 200 {
		t.Fatalf("revoke status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/claim", replacement.WorkerToken, nil).Code; got != 401 {
		t.Fatalf("revoked token status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerOne+"/register", replacement.WorkerToken, registerBody(validCapabilities)).Code; got != 401 {
		t.Fatalf("revoked token registration status %d", got)
	}
	if got := call("GET", "/v1/workers/"+workerOne+"/state", replacement.WorkerToken, nil).Code; got != 401 {
		t.Fatalf("revoked token state status %d", got)
	}
	var activeAttempt, activeJob string
	if err := db.QueryRow(context.Background(), `SELECT attempt_id,job_id FROM leases LIMIT 1`).Scan(&activeAttempt, &activeJob); err != nil {
		t.Fatal(err)
	}
	if got := call("POST", "/v1/attempts/"+activeAttempt+"/heartbeat", replacement.WorkerToken, leaseInput{FencingToken: 1}).Code; got != 401 {
		t.Fatalf("revoked worker heartbeat status %d", got)
	}
	if _, err := db.Exec(context.Background(), `UPDATE leases SET expires_at=now()-interval '1 second' WHERE attempt_id=$1`, activeAttempt); err != nil {
		t.Fatal(err)
	}
	if got := call("POST", "/v1/workers/"+workerTwo+"/claim", otherWorker.WorkerToken, nil).Code; got != 204 {
		t.Fatalf("post-revocation reconciliation claim status %d", got)
	}
	if err := db.QueryRow(context.Background(), `SELECT execution_state FROM jobs WHERE id=$1`, activeJob).Scan(&state); err != nil || state != "stale" {
		t.Fatalf("revoked worker lease was not reconciled: state=%s err=%v", state, err)
	}
	unmapped := json.RawMessage(`{"id":"unmapped-task","revision":1,"projectId":"second-project","scope":"Edit one file","workloadKind":"planning"}`)
	if got := call("POST", "/v1/projects/second-project/tasks", "admin", taskInput{ID: "unmapped-task", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: unmapped}); got.Code != 201 {
		t.Fatalf("unmapped task status %d: %s", got.Code, got.Body.String())
	}
	if got := call("POST", "/v1/workers/"+workerTwo+"/claim", otherWorker.WorkerToken, nil).Code; got != 409 {
		t.Fatalf("missing mapping claim status %d", got)
	}
	if got := call("PUT", "/v1/projects/second-project/models/planning", "admin", map[string]string{"modelId": "second-model"}).Code; got != 400 {
		t.Fatalf("disabled model mapping status %d", got)
	}
	if got := call("PUT", "/v1/models/second-model", "admin", map[string]any{"modelSlug": "gpt-updated", "enabled": true}).Code; got != 200 {
		t.Fatalf("model enable status %d", got)
	}
	if got := call("PUT", "/v1/projects/second-project/models/planning", "admin", map[string]string{"modelId": "second-model"}).Code; got != 200 {
		t.Fatalf("enabled model mapping status %d", got)
	}
	if got := call("PUT", "/v1/models/second-model", "admin", map[string]any{"modelSlug": "gpt-updated", "enabled": false}).Code; got != 200 {
		t.Fatalf("model disable status %d", got)
	}
	if got := call("POST", "/v1/workers/"+workerTwo+"/claim", otherWorker.WorkerToken, nil).Code; got != 409 {
		t.Fatalf("disabled model claim status %d", got)
	}
	var attempts int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM attempts WHERE job_id=(SELECT id FROM jobs WHERE task_id='unmapped-task')`).Scan(&attempts); err != nil || attempts != 0 {
		t.Fatalf("unavailable model created attempt: count=%d err=%v", attempts, err)
	}
}
