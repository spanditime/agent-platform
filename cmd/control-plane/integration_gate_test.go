package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
)

func TestPostgresObservedIntegrationGate(t *testing.T) {
	url := os.Getenv("AP_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	db, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const head = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const mergedCommit = "cccccccccccccccccccccccccccccccccccccccc"
	var mu sync.Mutex
	merged := false
	ciActor := "worker"
	ciSuccess := false
	ciFailure := false
	review := false
	protectionEnabled := true
	tokenRejected := false
	prCreated := 0
	forgejo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/branch_protections/main"):
			if tokenRejected {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if !protectionEnabled {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(`{"apply_to_admins":true,"required_approvals":1,"enable_status_check":true,"status_check_contexts":["ci/test"]}`))
		case strings.HasSuffix(r.URL.Path, "/pulls") && r.Method == "GET":
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(r.URL.Path, "/pulls") && r.Method == "POST":
			prCreated++
			_, _ = w.Write([]byte(`{"number":1,"draft":true,"head":{"sha":"` + head + `","ref":"feature"}}`))
		case strings.HasSuffix(r.URL.Path, "/pulls/1"):
			_, _ = w.Write([]byte(`{"number":1,"draft":false,"merged":` + boolText(merged) + `,"merge_commit_sha":"` + mergedCommit + `","head":{"sha":"` + head + `","ref":"feature"}}`))
		case strings.HasSuffix(r.URL.Path, "/pulls/2"):
			_, _ = w.Write([]byte(`{"number":2,"draft":false,"merged":true,"merge_commit_sha":"` + mergedCommit + `","head":{"sha":"` + head + `","ref":"unauthorized"}}`))
		case strings.HasSuffix(r.URL.Path, "/pulls/1/reviews"):
			if review {
				_, _ = w.Write([]byte(`[{"state":"APPROVED","commit_id":"` + head + `"}]`))
			} else {
				_, _ = w.Write([]byte(`[]`))
			}
		case strings.HasSuffix(r.URL.Path, "/pulls/2/reviews"):
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(r.URL.Path, "/statuses/"+head):
			switch {
			case ciFailure:
				_, _ = w.Write([]byte(`[{"id":2,"status":"failure","context":"ci/test","creator":{"login":"` + ciActor + `"}}]`))
			case ciSuccess:
				_, _ = w.Write([]byte(`[{"id":1,"status":"success","context":"ci/test","creator":{"login":"` + ciActor + `"}}]`))
			default:
				_, _ = w.Write([]byte(`[]`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer forgejo.Close()
	app := newAPI(db, config.ControlPlane{AdminToken: "admin", IntegrationToken: "integration", ForgejoURL: forgejo.URL, ForgejoAuthorization: "Basic fixture", ForgejoCIActor: "runner", ForgejoCIContext: "ci/test"})
	call := func(path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", path, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer admin")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	_, err = db.Exec(context.Background(), `INSERT INTO projects(id,repository_url,credential_ref,stable_branch,source_revision) VALUES('gate-fixture',$1,'none','main',$2)`, forgejo.URL+"/fixture/fixture.git", head)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(context.Background(), `INSERT INTO task_definitions(id,revision,project_id,source_commit,definition,approved_at) VALUES('gate-task',1,'gate-fixture',$1,'{}',now())`, head)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(context.Background(), `INSERT INTO jobs(id,task_id,task_revision,execution_state,integration_state) VALUES('gate-job','gate-task',1,'implemented','blocked')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(context.Background(), `INSERT INTO workers(id,capabilities,last_seen_at) VALUES('gate-worker','{}',now())`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(context.Background(), `INSERT INTO attempts(id,job_id,worker_id,fencing_token,state,baseline_commit,policy_revision,config_revision,result) VALUES('gate-attempt','gate-job','gate-worker',1,'completed',$1,'bootstrap-v1','bootstrap-v1',$2)`, head, `{"headCommit":"`+head+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := call("/v1/jobs/gate-job/publish", publicationInput{Branch: "feature", HeadCommit: head, Title: "Fixture"}); got.Code != 201 {
		t.Fatalf("publish=%d %s", got.Code, got.Body.String())
	}
	if prCreated != 1 {
		t.Fatalf("published %d PRs", prCreated)
	}
	if got := call("/v1/jobs/gate-job/publish", publicationInput{Branch: "feature", HeadCommit: head, Title: "Fixture"}); got.Code != 200 {
		t.Fatalf("duplicate publish=%d", got.Code)
	}
	if prCreated != 1 {
		t.Fatalf("duplicate PR created")
	}
	mu.Lock()
	protectionEnabled = false
	mu.Unlock()
	if got := call("/v1/jobs/gate-job/publish", publicationInput{Branch: "feature", HeadCommit: head, Title: "Fixture"}); got.Code != 409 || !strings.Contains(got.Body.String(), "forgejo_protection_unverified") {
		t.Fatalf("missing branch protection was not rejected: %d %s", got.Code, got.Body.String())
	}
	mu.Lock()
	protectionEnabled = true
	tokenRejected = true
	mu.Unlock()
	if got := call("/v1/jobs/gate-job/publish", publicationInput{Branch: "feature", HeadCommit: head, Title: "Fixture"}); got.Code != 409 || !strings.Contains(got.Body.String(), "forgejo_protection_unverified") {
		t.Fatalf("rotated or unavailable service token was not rejected: %d %s", got.Code, got.Body.String())
	}
	mu.Lock()
	tokenRejected = false
	mu.Unlock()
	check := func(want string) {
		t.Helper()
		got := call("/v1/jobs/gate-job/reconcile", map[string]any{})
		if got.Code != 200 || !strings.Contains(got.Body.String(), `"integrationState":"`+want+`"`) {
			t.Fatalf("reconcile want %s: %d %s", want, got.Code, got.Body.String())
		}
	}
	check("awaiting_approval")
	mu.Lock()
	review = true
	ciSuccess = true
	mu.Unlock()
	_, err = db.Exec(context.Background(), `INSERT INTO approvals(id,job_id,reviewed_commit,actor_ref,source,observed_at,evidence) VALUES('gate-stale-approval','gate-job',$1,'reviewer','api-human',now(),'{}')`, strings.Repeat("d", 40))
	if err != nil {
		t.Fatal(err)
	}
	check("awaiting_approval")
	_, err = db.Exec(context.Background(), `INSERT INTO approvals(id,job_id,reviewed_commit,actor_ref,source,observed_at,evidence) VALUES('gate-approval','gate-job',$1,'reviewer','api-human',now(),'{}')`, head)
	if err != nil {
		t.Fatal(err)
	}
	check("awaiting_approval")
	mu.Lock()
	ciSuccess = false
	ciFailure = true
	ciActor = "runner"
	mu.Unlock()
	check("awaiting_approval")
	mu.Lock()
	ciFailure = false
	ciSuccess = true
	mu.Unlock()
	check("approved")
	mu.Lock()
	merged = true
	mu.Unlock()
	check("merged")
	check("merged")
	var count int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM validation_runs WHERE job_id='gate-job'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate validation records %d err=%v", count, err)
	}
	_, err = db.Exec(context.Background(), `INSERT INTO task_definitions(id,revision,project_id,source_commit,definition,approved_at) VALUES('unauthorized-task',1,'gate-fixture',$1,'{}',now())`, head)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(context.Background(), `INSERT INTO jobs(id,task_id,task_revision,execution_state,integration_state) VALUES('unauthorized-job','unauthorized-task',1,'implemented','draft')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(context.Background(), `INSERT INTO pull_request_links(job_id,forgejo_repository,pull_request_number,head_commit) VALUES('unauthorized-job','fixture/fixture',2,$1)`, head)
	if err != nil {
		t.Fatal(err)
	}
	// An observed merge without matching approval must never become delivered.
	if got := call("/v1/jobs/unauthorized-job/reconcile", map[string]any{}); got.Code != 200 || !strings.Contains(got.Body.String(), `"integrationState":"rejected"`) {
		t.Fatalf("unauthorized merge was not rejected: %d %s", got.Code, got.Body.String())
	}
}
func boolText(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func TestPostgresDuplicateSignedForgejoEvent(t *testing.T) {
	url := os.Getenv("AP_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	db, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := newAPI(db, config.ControlPlane{ForgejoWebhookSecret: "fixture-secret"})
	const body = `{"action":"closed","pull_request":{"merged":true}}`
	mac := hmac.New(sha256.New, []byte("fixture-secret"))
	_, _ = mac.Write([]byte(body))
	signature := hex.EncodeToString(mac.Sum(nil))
	call := func(sig string) int {
		r := httptest.NewRequest("POST", "/v1/events/forgejo", strings.NewReader(body))
		r.Header.Set("X-Forgejo-Delivery", "fixture-delivery")
		r.Header.Set("X-Forgejo-Signature", sig)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Code
	}
	if got := call("bad"); got != 401 {
		t.Fatalf("unsigned event=%d", got)
	}
	if got := call(signature); got != 201 {
		t.Fatalf("first event=%d", got)
	}
	if got := call(signature); got != 200 {
		t.Fatalf("duplicate event=%d", got)
	}
	var count int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM event_inbox WHERE source='forgejo' AND event_id='fixture-delivery'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("event count %d err=%v", count, err)
	}
}
