package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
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
	app := newAPI(db, config.ControlPlane{AdminToken: "admin", WorkerToken: "worker", IntegrationToken: "integration"})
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
	if got := call("POST", "/v1/projects", "worker", projectInput{ID: "fixture", RepositoryURL: "https://example.invalid/repo", CredentialRef: "fixture", StableBranch: "main", SourceRevision: sha}).Code; got != 401 {
		t.Fatalf("unauthorized project status %d", got)
	}
	if got := call("POST", "/v1/projects", "admin", projectInput{ID: "fixture", RepositoryURL: "https://example.invalid/repo", CredentialRef: "fixture", StableBranch: "main", SourceRevision: sha}).Code; got != 201 {
		t.Fatalf("create project status %d", got)
	}
	def := json.RawMessage(`{"id":"bootstrap","revision":1,"projectId":"fixture"}`)
	if got := call("POST", "/v1/projects/fixture/tasks", "admin", taskInput{ID: "bootstrap", Revision: 1, SourceCommit: sha, Bootstrap: false, Definition: def}).Code; got != 400 {
		t.Fatalf("unmarked task status %d", got)
	}
	resp := call("POST", "/v1/projects/fixture/tasks", "admin", taskInput{ID: "bootstrap", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: def})
	if resp.Code != 201 {
		t.Fatalf("create task status %d: %s", resp.Code, resp.Body.String())
	}
	if got := call("POST", "/v1/workers/register", "worker", workerInput{ID: "worker-one", Capabilities: json.RawMessage(`{"runtime":"fake"}`)}).Code; got != 200 {
		t.Fatalf("register worker status %d", got)
	}
	resp = call("POST", "/v1/workers/worker-one/claim", "worker", nil)
	if resp.Code != 200 {
		t.Fatalf("claim status %d: %s", resp.Code, resp.Body.String())
	}
	var claim struct {
		JobID        string `json:"jobId"`
		AttemptID    string `json:"attemptId"`
		FencingToken int64  `json:"fencingToken"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &claim); err != nil {
		t.Fatal(err)
	}
	if got := call("POST", "/v1/workers/worker-one/claim", "worker", nil).Code; got != 204 {
		t.Fatalf("duplicate claim status %d", got)
	}
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", "worker", completeInput{FencingToken: claim.FencingToken + 1, Result: json.RawMessage(`{}`)}).Code; got != 409 {
		t.Fatalf("stale token status %d", got)
	}
	_, err = db.Exec(context.Background(), `UPDATE leases SET expires_at=now()-interval '1 second' WHERE attempt_id=$1`, claim.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	// Recreate the API handler to exercise recovery from persisted database state.
	app = newAPI(db, config.ControlPlane{AdminToken: "admin", WorkerToken: "worker", IntegrationToken: "integration"})
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", "worker", completeInput{FencingToken: claim.FencingToken, Result: json.RawMessage(`{}`)}).Code; got != 409 {
		t.Fatalf("expired completion status %d", got)
	}
	if got := call("POST", "/v1/workers/worker-one/claim", "worker", nil).Code; got != 204 {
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
	second := json.RawMessage(`{"id":"bootstrap-two","revision":1,"projectId":"fixture"}`)
	if got := call("POST", "/v1/projects/fixture/tasks", "admin", taskInput{ID: "bootstrap-two", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: second}); got.Code != 201 {
		t.Fatalf("second task status %d: %s", got.Code, got.Body.String())
	}
	resp = call("POST", "/v1/workers/worker-one/claim", "worker", nil)
	if resp.Code != 200 {
		t.Fatalf("second claim status %d: %s", resp.Code, resp.Body.String())
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &claim); err != nil {
		t.Fatal(err)
	}
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/heartbeat", "worker", leaseInput{FencingToken: claim.FencingToken}).Code; got != 200 {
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
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", "worker", completeInput{FencingToken: claim.FencingToken, Result: fakeResult}).Code; got != 200 {
		t.Fatalf("completion status %d", got)
	}
	if got := call("POST", "/v1/attempts/"+claim.AttemptID+"/complete", "worker", completeInput{FencingToken: claim.FencingToken, Result: fakeResult}).Code; got != 409 {
		t.Fatalf("duplicate completion status %d", got)
	}
	third := json.RawMessage(`{"id":"bootstrap-three","revision":1,"projectId":"fixture"}`)
	if got := call("POST", "/v1/projects/fixture/tasks", "admin", taskInput{ID: "bootstrap-three", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: third}); got.Code != 201 {
		t.Fatalf("third task status %d", got.Code)
	}
	results := make([]int, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = call("POST", "/v1/workers/worker-one/claim", "worker", nil).Code
		}(i)
	}
	wg.Wait()
	if !((results[0] == 200 && results[1] == 204) || (results[0] == 204 && results[1] == 200)) {
		t.Fatalf("concurrent claims %v", results)
	}
}
