package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
)

func TestPostgresGitProxyUsesServiceCredential(t *testing.T) {
	databaseURL := os.Getenv("AP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	db, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token service-secret" || r.URL.Path != "/owner/repo.git/info/refs" || r.URL.Query().Get("service") != "git-upload-pack" {
			t.Errorf("unexpected Forgejo request: path=%s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
		_, _ = io.WriteString(w, "fixture-advertisement")
	}))
	defer upstream.Close()
	const workerToken = "1111111111111111111111111111111111111111111111111111111111111111"
	const gitToken = "2222222222222222222222222222222222222222222222222222222222222222"
	workerHash, gitHash := sha256.Sum256([]byte(workerToken)), sha256.Sum256([]byte(gitToken))
	ctx := context.Background()
	statements := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO projects(id,repository_url,credential_ref,stable_branch,source_revision) VALUES('git-proxy-project',$1,'fixture','main',$2)`, []any{upstream.URL + "/owner/repo.git", strings.Repeat("a", 40)}},
		{`INSERT INTO task_definitions(id,revision,project_id,source_commit,definition,approved_at) VALUES('git-proxy-task',1,'git-proxy-project',$1,'{}',now())`, []any{strings.Repeat("a", 40)}},
		{`INSERT INTO jobs(id,task_id,task_revision,execution_state,integration_state) VALUES('git-proxy-job','git-proxy-task',1,'running','blocked')`, nil},
		{`INSERT INTO workers(id,capabilities,state,token_hash) VALUES('git-proxy-worker','{}','active',$1)`, []any{workerHash[:]}},
		{`INSERT INTO attempts(id,job_id,worker_id,fencing_token,state,baseline_commit,policy_revision,config_revision,git_token_hash) VALUES('git-proxy-attempt','git-proxy-job','git-proxy-worker',1,'running',$1,'fixture','fixture',$2)`, []any{strings.Repeat("a", 40), gitHash[:]}},
		{`INSERT INTO leases(job_id,attempt_id,fencing_token,expires_at) VALUES('git-proxy-job','git-proxy-attempt',1,now()+interval '1 minute')`, nil},
	}
	for _, statement := range statements {
		if _, err := db.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, sql := range []string{`DELETE FROM leases WHERE job_id='git-proxy-job'`, `DELETE FROM attempts WHERE id='git-proxy-attempt'`, `DELETE FROM workers WHERE id='git-proxy-worker'`, `DELETE FROM jobs WHERE id='git-proxy-job'`, `DELETE FROM task_definitions WHERE id='git-proxy-task'`, `DELETE FROM projects WHERE id='git-proxy-project'`} {
			_, _ = db.Exec(ctx, sql)
		}
	}()
	app := newAPI(db, config.ControlPlane{ForgejoURL: upstream.URL, ForgejoAuthorization: "token service-secret"})
	request := httptest.NewRequest("GET", "/v1/git/git-proxy-attempt/owner/repo.git/info/refs?service=git-upload-pack", nil)
	request.Header.Set("Authorization", "Bearer "+gitToken)
	request.Header.Set("X-Agent-Worker", workerToken)
	response := httptest.NewRecorder()
	app.ServeHTTP(response, request)
	if response.Code != 200 || response.Body.String() != "fixture-advertisement" || strings.Contains(response.Body.String(), "service-secret") {
		t.Fatalf("Git proxy response %d: %s", response.Code, response.Body.String())
	}
	command := strings.Repeat("0", 40) + " " + strings.Repeat("a", 40) + " refs/heads/main\x00report-status\n"
	packet := fmt.Sprintf("%04x%s0000PACK", len(command)+4, command)
	push := httptest.NewRequest("POST", "/v1/git/git-proxy-attempt/owner/repo.git/git-receive-pack", strings.NewReader(packet))
	push.Header.Set("Authorization", "Bearer "+gitToken)
	push.Header.Set("X-Agent-Worker", workerToken)
	pushResponse := httptest.NewRecorder()
	app.ServeHTTP(pushResponse, push)
	if pushResponse.Code != 403 || !strings.Contains(pushResponse.Body.String(), "protected_branch_push") {
		t.Fatalf("protected branch push %d: %s", pushResponse.Code, pushResponse.Body.String())
	}
}
