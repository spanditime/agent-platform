package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
)

func TestPostgresPermanentFailureNotRedispatched(t *testing.T) {
	databaseURL := os.Getenv("AP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	db, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.ControlPlane{AdminToken: "admin", ChatGPTCredentialKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32)), ForgejoURL: "https://example.invalid", ForgejoAuthorization: "token fixture", ForgejoCommitName: "Fixture Service", ForgejoCommitEmail: "service@example.invalid"}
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
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	const sha = "2222222222222222222222222222222222222222"
	sealed, err := (&api{cfg: cfg}).sealTokens(chatGPTTokens{AccessToken: "fixture-access", RefreshToken: "fixture-refresh", IDToken: "fixture-id", Scope: chatGPTScope, ExpiresIn: 3600})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(context.Background(), `INSERT INTO chatgpt_connections(id,client_id,host_id,subject,email,scopes,token_ciphertext,expires_at,revision) VALUES('default','oaiapp_fixture','urn:uuid:fixture','subject','fixture@example.invalid',ARRAY['chatgpt.tokens.use.direct'],$1,now()+interval '1 hour',1) ON CONFLICT(id) DO UPDATE SET token_ciphertext=EXCLUDED.token_ciphertext,expires_at=now()+interval '1 hour',connected=true`, sealed); err != nil {
		t.Fatal(err)
	}
	project := policyProjectInput("perm-fixture", "https://example.invalid/perm/repo", sha)
	if got := call("POST", "/v1/projects", "admin", project); got.Code != 201 {
		t.Fatalf("create project %d: %s", got.Code, got.Body.String())
	}
	definition := json.RawMessage(`{"id":"perm-task","revision":1,"projectId":"perm-fixture","scope":"Produce a permanent failure","workloadKind":"development"}`)
	if got := call("POST", "/v1/projects/perm-fixture/tasks", "admin", taskInput{ID: "perm-task", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: definition}); got.Code != 201 {
		t.Fatalf("create task %d: %s", got.Code, got.Body.String())
	}
	if got := call("POST", "/v1/models", "admin", policyModelInput("perm-model", "", "gpt-fixture")); got.Code != 201 {
		t.Fatalf("create model %d: %s", got.Code, got.Body.String())
	}
	if got := call("PUT", "/v1/projects/perm-fixture/models/development", "admin", map[string]string{"modelId": "perm-model"}); got.Code != 200 {
		t.Fatalf("map model %d: %s", got.Code, got.Body.String())
	}
	created := call("POST", "/v1/workers", "admin", map[string]string{})
	if created.Code != 201 {
		t.Fatalf("create worker %d: %s", created.Code, created.Body.String())
	}
	var worker struct {
		ID          string `json:"id"`
		WorkerToken string `json:"workerToken"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &worker); err != nil {
		t.Fatal(err)
	}
	capabilities := map[string]any{"capabilities": map[string]string{"runtime": "opencode", "profile": "disposable-fixture", "environment": "nix-flake"}}
	if got := call("POST", "/v1/workers/"+worker.ID+"/register", worker.WorkerToken, capabilities); got.Code != 200 {
		t.Fatalf("register %d: %s", got.Code, got.Body.String())
	}
	if got := call("POST", "/v1/workers/"+worker.ID+"/active", "admin", map[string]string{}); got.Code != 200 {
		t.Fatalf("activate %d: %s", got.Code, got.Body.String())
	}
	claimed := call("POST", "/v1/workers/"+worker.ID+"/claim", worker.WorkerToken, map[string]any{})
	if claimed.Code != 200 {
		t.Fatalf("claim %d: %s", claimed.Code, claimed.Body.String())
	}
	var claim struct {
		JobID        string `json:"jobId"`
		AttemptID    string `json:"attemptId"`
		FencingToken int64  `json:"fencingToken"`
	}
	if err := json.Unmarshal(claimed.Body.Bytes(), &claim); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(context.Background(), `INSERT INTO delivery_queue(id,project_id,source_revision,change_id,task_id,priority,state,job_id) VALUES('perm-queue-1','perm-fixture',$1,'01-perm','1.1',1,'running',$2)`, sha, claim.JobID); err != nil {
		t.Fatal(err)
	}
	result := map[string]any{
		"error":            "pre-commit fix-attempt limit 1 reached",
		"permanentFailure": true,
		"retryable":        false,
		"failureKind":      "fix_limit_reached",
		"changedFiles":     []string{},
		"sessionState":     "failed",
	}
	completed := call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", worker.WorkerToken, completeInput{FencingToken: claim.FencingToken, ExitStatus: 1, Result: mustJSON(t, result)})
	if completed.Code != 200 || !strings.Contains(completed.Body.String(), `"permanentFailure":true`) || !strings.Contains(completed.Body.String(), `"retryable":false`) || !strings.Contains(completed.Body.String(), `"failureKind":"fix_limit_reached"`) {
		t.Fatalf("complete permanent failure %d: %s", completed.Code, completed.Body.String())
	}
	var jobState, attemptState string
	var attempts int
	if err := db.QueryRow(context.Background(), `SELECT execution_state FROM jobs WHERE id=$1`, claim.JobID).Scan(&jobState); err != nil || jobState != "failed" {
		t.Fatalf("job state=%q err=%v", jobState, err)
	}
	if err := db.QueryRow(context.Background(), `SELECT state FROM attempts WHERE id=$1`, claim.AttemptID).Scan(&attemptState); err != nil || attemptState != "failed" {
		t.Fatalf("attempt state=%q err=%v", attemptState, err)
	}
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM attempts WHERE job_id=$1`, claim.JobID).Scan(&attempts); err != nil || attempts != 1 {
		t.Fatalf("attempt count=%d err=%v", attempts, err)
	}
	var queueState, queueReason, blockerReason string
	if err := db.QueryRow(context.Background(), `SELECT state,reason FROM delivery_queue WHERE id='perm-queue-1'`).Scan(&queueState, &queueReason); err != nil || queueState != "stopped" || !strings.Contains(queueReason, "fix-attempt limit") {
		t.Fatalf("queue state=%q reason=%q err=%v", queueState, queueReason, err)
	}
	if err := db.QueryRow(context.Background(), `SELECT reason FROM project_blockers WHERE project_id='perm-fixture' AND change_id='01-perm' AND kind='validation-failed'`).Scan(&blockerReason); err != nil || !strings.Contains(blockerReason, "permanent non-retryable failure") {
		t.Fatalf("queue blocker reason=%q err=%v", blockerReason, err)
	}
	if got := call("POST", "/v1/workers/"+worker.ID+"/claim", worker.WorkerToken, map[string]any{}); got.Code != 204 {
		t.Fatalf("permanent failure was redispatched: status %d %s", got.Code, got.Body.String())
	}

	// A retryable=false result without the explicit permanentFailure flag is
	// also stored as a failed, non-retryable attempt and reports its last error.
	definitionTwo := json.RawMessage(`{"id":"perm-task-two","revision":1,"projectId":"perm-fixture","scope":"Produce another permanent failure","workloadKind":"development"}`)
	if got := call("POST", "/v1/projects/perm-fixture/tasks", "admin", taskInput{ID: "perm-task-two", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: definitionTwo}); got.Code != 201 {
		t.Fatalf("create second task %d: %s", got.Code, got.Body.String())
	}
	claimed = call("POST", "/v1/workers/"+worker.ID+"/claim", worker.WorkerToken, map[string]any{})
	if claimed.Code != 200 {
		t.Fatalf("claim second %d: %s", claimed.Code, claimed.Body.String())
	}
	if err := json.Unmarshal(claimed.Body.Bytes(), &claim); err != nil {
		t.Fatal(err)
	}
	secondResult := map[string]any{"failureKind": "fix_limit_reached", "retryable": false, "lastError": "pre-commit rejected change", "changedFiles": []string{}}
	completed = call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", worker.WorkerToken, completeInput{FencingToken: claim.FencingToken, ExitStatus: 0, Result: mustJSON(t, secondResult)})
	if completed.Code != 200 || !strings.Contains(completed.Body.String(), `"executionState":"failed"`) || !strings.Contains(completed.Body.String(), `"permanentFailure":true`) {
		t.Fatalf("complete non-retryable failure %d: %s", completed.Code, completed.Body.String())
	}
	if got := call("POST", "/v1/workers/"+worker.ID+"/claim", worker.WorkerToken, map[string]any{}); got.Code != 204 {
		t.Fatalf("non-retryable failure was redispatched: status %d %s", got.Code, got.Body.String())
	}
}

func mustJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
