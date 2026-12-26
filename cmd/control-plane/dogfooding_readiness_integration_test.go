package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spanditime/agent-platform/internal/worker/isolation"
)

// TestPostgresDogfoodingSelfRegistrationAndActiveChangeDiscovery registers the
// real repository manifest, roles and agent policy against the control plane,
// scans the current active OpenSpec changes at an exact revision and verifies
// the queue rejects unapproved changes without creating jobs. It is a readiness
// check for 07-dogfood-first-change.
func TestPostgresDogfoodingSelfRegistrationAndActiveChangeDiscovery(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(repoRoot, "project.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	profile, err := isolation.ParseProfile(manifest)
	if err != nil {
		t.Fatalf("repository project.yaml sandbox profile invalid: %v", err)
	}
	if profile.Backend != isolation.BackendDockerSandboxes || profile.Revision == "" {
		t.Fatalf("unexpected sandbox profile: %+v", profile)
	}
	policy, err := os.ReadFile(filepath.Join(repoRoot, ".agent-platform", "agents.yml"))
	if err != nil {
		t.Fatal(err)
	}
	roleEntries, err := os.ReadDir(filepath.Join(repoRoot, ".agents", "roles"))
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]json.RawMessage{}
	for _, entry := range roleEntries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(repoRoot, ".agents", "roles", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(string(raw))
		roles[strings.TrimSuffix(entry.Name(), ".yaml")] = encoded
	}
	if _, ok := roles["developer"]; !ok {
		t.Fatal("repository developer role missing")
	}

	const revision = "1111111111111111111111111111111111111111"
	files := map[string]string{"project.yaml": string(manifest)}
	changesDir := filepath.Join(repoRoot, "openspec", "changes")
	activeChanges := []string{}
	err = filepath.WalkDir(changesDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "openspec/changes/archive/") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[rel] = string(raw)
		parts := strings.Split(rel, "/")
		if len(parts) >= 4 && parts[2] != "archive" {
			activeChanges = append(activeChanges, parts[2])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeQueueSource{head: revision, revisions: map[string]map[string]string{revision: files}}
	app := newAPIWithQueueSource(db, cfg, fake)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key = %d %s", rec.Code, rec.Body.String())
	}
	projectBody := map[string]any{
		"id": "agent-platform", "repositoryUrl": "https://example.invalid/agent-platform/agent-platform",
		"credentialRef": "none", "stableBranch": "main", "sourceRevision": revision,
		"agentPolicy": string(policy), "roles": roles,
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", projectBody, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("register repository = %d %s", rec.Code, rec.Body.String())
	}
	configureQueueModel(t, app, cookie, csrf, "agent-platform", "agent-platform-model", []string{"coding", "tool-use", "structured-output"})
	scan := adminCall(t, app, http.MethodPost, "/v1/projects/agent-platform/scan", map[string]string{"revision": revision}, cookie, csrf)
	if scan.Code != http.StatusOK {
		t.Fatalf("scan repository = %d %s", scan.Code, scan.Body.String())
	}
	summary := decodeObject(t, scan)["scan"].(map[string]any)
	if summary["status"] != "complete" {
		t.Fatalf("repository scan summary = %v", summary)
	}
	var discovered, blocked, waiting int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM project_changes WHERE project_id='agent-platform' AND source_revision=$1`, revision).Scan(&discovered); err != nil {
		t.Fatal(err)
	}
	if discovered < 7 {
		t.Fatalf("expected many discovered active changes, got %d", discovered)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM delivery_queue WHERE project_id='agent-platform' AND source_revision=$1 AND state='blocked'`, revision).Scan(&blocked); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM delivery_queue WHERE project_id='agent-platform' AND source_revision=$1 AND state='waiting'`, revision).Scan(&waiting); err != nil {
		t.Fatal(err)
	}
	if blocked == 0 || waiting != 0 {
		t.Fatalf("unapproved active changes not blocked: blocked=%d waiting=%d", blocked, waiting)
	}
	for _, changeID := range []string{"07-dogfood-first-change", "14-continuous-scheduling"} {
		var blockers int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM project_blockers WHERE project_id='agent-platform' AND change_id=$1 AND kind='plan-unapproved' AND status='open'`, changeID).Scan(&blockers); err != nil || blockers == 0 {
			t.Fatalf("%s plan-unapproved blockers = %d err=%v", changeID, blockers, err)
		}
	}
	dispatch := adminCall(t, app, http.MethodPost, "/v1/projects/agent-platform/queue/dispatch", map[string]string{}, cookie, csrf)
	if dispatch.Code != http.StatusOK {
		t.Fatalf("dispatch = %d %s", dispatch.Code, dispatch.Body.String())
	}
	dispatchBody := decodeObject(t, dispatch)["dispatch"].(map[string]any)
	if len(dispatchBody["created"].([]any)) != 0 {
		t.Fatalf("unapproved changes were dispatched: %s", dispatch.Body.String())
	}
	if reason, _ := dispatchBody["reason"].(string); reason == "" {
		t.Fatalf("dispatch did not explain blocked readiness: %s", dispatch.Body.String())
	}
	var jobs int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatalf("jobs created for unapproved repository changes: %d err=%v", jobs, err)
	}
	_ = activeChanges
}
