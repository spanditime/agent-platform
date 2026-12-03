package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
)

func TestPostgresAPIProviderRouting(t *testing.T) {
	databaseURL := os.Getenv("AP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	db, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	defer db.Exec(context.Background(), `DELETE FROM api_providers WHERE id='deepseek'`)
	var forwarded atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer deepseek-fixture-key" {
			t.Errorf("unexpected upstream route or credential")
			w.WriteHeader(401)
			return
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["model"] != "deepseek-flash" || body["stream"] != true || body["store"] != nil {
			t.Errorf("invalid proxied body: %v", body)
		}
		forwarded.Store(true)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer upstream.Close()
	cfg := config.ControlPlane{AdminToken: "admin", ChatGPTCredentialKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{6}, 32)), ForgejoURL: "https://example.invalid", ForgejoAuthorization: "token fixture", ForgejoCommitName: "Fixture Service", ForgejoCommitEmail: "service@example.invalid"}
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
	if got := call("POST", "/v1/providers", "worker", apiProviderInput{ID: "deepseek", BaseURL: upstream.URL, APIKey: "deepseek-fixture-key", Enabled: true}); got.Code != 401 {
		t.Fatalf("unauthorized provider status %d", got.Code)
	}
	provider := call("POST", "/v1/providers", "admin", apiProviderInput{ID: "deepseek", BaseURL: upstream.URL, APIKey: "deepseek-fixture-key", Enabled: true})
	if provider.Code != 201 || strings.Contains(provider.Body.String(), "deepseek-fixture-key") {
		t.Fatalf("provider create %d: %s", provider.Code, provider.Body.String())
	}
	var sealed []byte
	if err := db.QueryRow(context.Background(), `SELECT key_ciphertext FROM api_providers WHERE id='deepseek'`).Scan(&sealed); err != nil || bytes.Contains(sealed, []byte("deepseek-fixture-key")) {
		t.Fatalf("provider key not encrypted: %v", err)
	}
	if got := call("GET", "/v1/providers", "admin", nil); got.Code != 200 || strings.Contains(got.Body.String(), "deepseek-fixture-key") {
		t.Fatalf("unsafe provider list: %s", got.Body.String())
	}
	const sha = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if got := call("POST", "/v1/projects", "admin", projectInput{ID: "deepseek-project", RepositoryURL: "https://example.invalid/fixture/repo", CredentialRef: "fixture", StableBranch: "main", SourceRevision: sha}); got.Code != 201 {
		t.Fatalf("project status %d", got.Code)
	}
	if got := call("POST", "/v1/models", "admin", modelInput{ID: "cheap-bugfix", ProviderID: "deepseek", ModelSlug: "deepseek-flash", Enabled: true}); got.Code != 201 {
		t.Fatalf("model status %d: %s", got.Code, got.Body.String())
	}
	if got := call("PUT", "/v1/projects/deepseek-project/models/bugfix", "admin", map[string]string{"modelId": "cheap-bugfix"}); got.Code != 200 {
		t.Fatalf("mapping status %d", got.Code)
	}
	definition := json.RawMessage(`{"id":"fix-one","revision":1,"projectId":"deepseek-project","scope":"Fix one bug","workloadKind":"bugfix"}`)
	if got := call("POST", "/v1/projects/deepseek-project/tasks", "admin", taskInput{ID: "fix-one", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: definition}); got.Code != 201 {
		t.Fatalf("task status %d: %s", got.Code, got.Body.String())
	}
	created := call("POST", "/v1/workers", "admin", map[string]string{"id": "deepseek-worker"})
	if created.Code != 201 {
		t.Fatalf("worker status %d", created.Code)
	}
	var enrollment struct {
		EnrollmentToken string `json:"enrollmentToken"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &enrollment); err != nil {
		t.Fatal(err)
	}
	enrolled := call("POST", "/v1/workers/enroll", "", map[string]any{"id": "deepseek-worker", "enrollmentToken": enrollment.EnrollmentToken, "capabilities": map[string]string{"runtime": "opencode", "environment": "nix-flake", "profile": "disposable-fixture"}})
	if enrolled.Code != 200 {
		t.Fatalf("enroll status %d: %s", enrolled.Code, enrolled.Body.String())
	}
	var worker struct {
		WorkerToken string `json:"workerToken"`
	}
	if err := json.Unmarshal(enrolled.Body.Bytes(), &worker); err != nil {
		t.Fatal(err)
	}
	claimed := call("POST", "/v1/workers/deepseek-worker/claim", worker.WorkerToken, nil)
	if claimed.Code != 200 || strings.Contains(claimed.Body.String(), "deepseek-fixture-key") {
		t.Fatalf("claim status %d: %s", claimed.Code, claimed.Body.String())
	}
	var claim struct {
		AttemptID      string `json:"attemptId"`
		InferenceToken string `json:"inferenceToken"`
		ProviderID     string `json:"providerId"`
		Model          string `json:"model"`
	}
	if err := json.Unmarshal(claimed.Body.Bytes(), &claim); err != nil {
		t.Fatal(err)
	}
	if claim.ProviderID != "deepseek" || claim.Model != "deepseek-flash" {
		t.Fatalf("wrong model routing: %s", claimed.Body.String())
	}
	proxied := call("POST", "/v1/inference/"+claim.AttemptID+"/chat/completions", claim.InferenceToken, map[string]any{"model": "other", "stream": false, "store": true, "messages": []any{map[string]string{"role": "user", "content": "test"}}})
	if proxied.Code != 200 || !forwarded.Load() {
		t.Fatalf("proxy status %d: %s", proxied.Code, proxied.Body.String())
	}
	if got := call("PUT", "/v1/providers/deepseek", "admin", map[string]any{"baseUrl": upstream.URL, "enabled": false}); got.Code != 200 {
		t.Fatalf("disable status %d", got.Code)
	}
	if got := call("POST", "/v1/inference/"+claim.AttemptID+"/chat/completions", claim.InferenceToken, map[string]any{"messages": []any{}}); got.Code != 503 {
		t.Fatalf("disabled provider grant status %d", got.Code)
	}
}
