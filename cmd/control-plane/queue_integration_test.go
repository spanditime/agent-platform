package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spanditime/agent-platform/internal/adapters/forgejo"
)

type fakeQueueSource struct {
	mu        sync.Mutex
	head      string
	revisions map[string]map[string]string
}

func (f *fakeQueueSource) setHead(revision string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.head = revision
}

func (f *fakeQueueSource) StableRevision(ctx context.Context, repositoryURL, stableBranch string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.head, nil
}

func (f *fakeQueueSource) ReadFile(ctx context.Context, repositoryURL, path, ref string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	files := f.revisions[ref]
	content, ok := files[path]
	return content, ok, nil
}

func (f *fakeQueueSource) ListDir(ctx context.Context, repositoryURL, path, ref string) ([]sourceEntry, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	files := f.revisions[ref]
	prefix := strings.TrimSuffix(path, "/") + "/"
	dirs := map[string]bool{}
	items := []sourceEntry{}
	found := false
	for file := range files {
		if !strings.HasPrefix(file, prefix) {
			continue
		}
		found = true
		rest := strings.TrimPrefix(file, prefix)
		if index := strings.IndexByte(rest, '/'); index >= 0 {
			name := rest[:index]
			if !dirs[name] {
				dirs[name] = true
				items = append(items, sourceEntry{Name: name, Path: prefix + name, IsDir: true})
			}
			continue
		}
		items = append(items, sourceEntry{Name: rest, Path: file, IsDir: false})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, found, nil
}

func queueProjectBody(id, repoURL, revision string) map[string]any {
	policy := policyTestDocument("disposable-fixture", "developer", `"cmd/**", "tests/**", "openspec/changes/**"`)
	return map[string]any{
		"id": id, "repositoryUrl": repoURL, "credentialRef": "none", "stableBranch": "main", "sourceRevision": revision,
		"roles": map[string]any{"developer": policyTestRole}, "agentPolicy": policy,
	}
}

func configureQueueModel(t *testing.T, app http.Handler, cookie *http.Cookie, csrf, projectID, modelID string, capabilities []string) {
	t.Helper()
	if rec := adminCall(t, app, http.MethodPost, "/v1/providers", map[string]any{"id": "queue-provider", "baseUrl": "https://api.example.invalid", "apiKey": "queue-provider-key", "enabled": true}, cookie, csrf); rec.Code != http.StatusCreated && rec.Code != http.StatusConflict {
		t.Fatalf("create provider status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/models", map[string]any{"id": modelID, "providerId": "queue-provider", "modelSlug": "fixture-model", "enabled": true, "capabilities": capabilities}, cookie, csrf); rec.Code != http.StatusCreated && rec.Code != http.StatusConflict {
		t.Fatalf("create model status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPut, "/v1/projects/"+projectID+"/models/development", map[string]string{"modelId": modelID}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("map model status %d: %s", rec.Code, rec.Body.String())
	}
}

func changeFiles(changeID, proposal, tasks string) map[string]string {
	files := map[string]string{
		"proposal.md":              proposal,
		"design.md":                "# Design\n",
		"tasks.md":                 tasks,
		"specs/capability/spec.md": "# Spec\n",
		"plan-approval.yaml":       "apiVersion: platform/v1alpha1\nkind: PlanApproval\nchange: " + changeID + "\napprovedBy: human-reviewer\napprovedAt: \"2026-12-16T12:00:00Z\"\n",
	}
	return files
}

func addRevision(fake *fakeQueueSource, revision string, changes map[string]map[string]string, maxParallel int) {
	files := map[string]string{
		"project.yaml": fmt.Sprintf("apiVersion: platform/v1alpha1\nkind: Project\nmetadata: {id: fixture}\nknowledge:\n  changes: openspec/changes\nexecution:\n  maxParallelAgents: %d\n", maxParallel),
	}
	for changeID, change := range changes {
		for name, content := range change {
			files["openspec/changes/"+changeID+"/"+name] = content
		}
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.revisions[revision] = files
}

func findBlocker(t *testing.T, items []map[string]any, changeID, kind string) map[string]any {
	t.Helper()
	for _, item := range items {
		if item["changeId"] == changeID && item["kind"] == kind {
			return item
		}
	}
	t.Fatalf("blocker %s/%s not found in %v", changeID, kind, items)
	return nil
}

func TestPostgresChangeQueueProjectionsReadinessAndIdempotency(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	const r1 = "1111111111111111111111111111111111111111"
	const r2 = "2222222222222222222222222222222222222222"
	const r3 = "3333333333333333333333333333333333333333"
	fake := &fakeQueueSource{head: r1, revisions: map[string]map[string]string{}}
	changes1 := map[string]map[string]string{
		"01-base":      changeFiles("01-base", "# Base\n", "- [ ] 1.1 Base task <!-- agent-platform-task: conflictKeys=base -->\n"),
		"02-dependent": changeFiles("02-dependent", "# Dependent\n", "- [ ] 2.1 Dependent task <!-- agent-platform-task: dependsOn=01-base -->\n"),
		"03-missing": {
			"proposal.md": "# Missing\n", "tasks.md": "- [ ] 3.1 Task\n", "specs/capability/spec.md": "# Spec\n",
			"plan-approval.yaml": "apiVersion: platform/v1alpha1\nkind: PlanApproval\nchange: 03-missing\napprovedBy: human-reviewer\napprovedAt: \"2026-12-16T12:00:00Z\"\n",
		},
		"04-question": changeFiles("04-question", "# Question\n", "- [ ] 4.1 Task\n"),
		"05-unapproved": {
			"proposal.md": "# Unapproved\n", "design.md": "# Design\n", "tasks.md": "- [ ] 5.1 Task\n", "specs/capability/spec.md": "# Spec\n",
		},
		"06-protected":              changeFiles("06-protected", "# Protected\n", "- [ ] 6.1 Task <!-- agent-platform-task: protectedPaths=project.yaml -->\n"),
		"07-malformed":              changeFiles("07-malformed", "# Malformed\n", "- [y] broken checkbox\n"),
		"09-secret":                 changeFiles("09-secret", "# Secret\n", "- [ ] 9.1 Task <!-- agent-platform-task: secrets=external-api -->\n"),
		"archive/2026-12-16-00-old": changeFiles("00-old", "# Old\n", "- [ ] 1.1 Old task\n"),
	}
	changes1["04-question"]["specs/capability/spec.md"] = "# Spec\n- OPEN QUESTION: Should this question be resolved?\n"
	addRevision(fake, r1, changes1, 2)
	changes2 := map[string]map[string]string{}
	for id, files := range changes1 {
		if strings.HasPrefix(id, "archive/") {
			changes2[id] = files
			continue
		}
		copyFiles := map[string]string{}
		for name, content := range files {
			copyFiles[name] = content
		}
		changes2[id] = copyFiles
	}
	changes2["01-base"]["tasks.md"] = "- [x] 1.1 Base task <!-- agent-platform-task: conflictKeys=base -->\n"
	changes2["03-missing"]["design.md"] = "# Design\n"
	delete(changes2["04-question"], "specs/capability/spec.md")
	changes2["04-question"]["specs/capability/spec.md"] = "# Spec\n"
	addRevision(fake, r2, changes2, 2)
	changes3 := map[string]map[string]string{}
	for id, files := range changes2 {
		copyFiles := map[string]string{}
		for name, content := range files {
			copyFiles[name] = content
		}
		changes3[id] = copyFiles
	}
	changes3["04-question"]["specs/capability/spec.md"] = "# Spec\n- OPEN QUESTION: Should this question be resolved?\n"
	addRevision(fake, r3, changes3, 2)

	app := newAPIWithQueueSource(db, cfg, fake)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody("queue-proj", "https://example.invalid/fixture/repo", r1), cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create project status %d: %s", rec.Code, rec.Body.String())
	}
	configureQueueModel(t, app, cookie, csrf, "queue-proj", "queue-model", []string{"coding", "tool-use", "structured-output"})

	scan := adminCall(t, app, http.MethodPost, "/v1/projects/queue-proj/scan", map[string]string{"revision": r1}, cookie, csrf)
	if scan.Code != http.StatusOK {
		t.Fatalf("scan status %d: %s", scan.Code, scan.Body.String())
	}
	firstScan := decodeObject(t, scan)["scan"].(map[string]any)
	if firstScan["status"] != "complete" || int(firstScan["changes"].(float64)) != 8 {
		t.Fatalf("unexpected scan summary: %v", firstScan)
	}
	if strings.Contains(scan.Body.String(), "archive/2026-12-16-00-old") {
		t.Fatalf("archived change leaked into scan response: %s", scan.Body.String())
	}
	blockersRec := adminCall(t, app, http.MethodGet, "/v1/projects/queue-proj/blockers?status=open", nil, cookie, "")
	var blockerItems []map[string]any
	if err := json.Unmarshal(blockersRec.Body.Bytes(), &blockerItems); err != nil {
		t.Fatal(err)
	}
	findBlocker(t, blockerItems, "02-dependent", "dependency-not-delivered")
	findBlocker(t, blockerItems, "03-missing", "missing-artifact")
	findBlocker(t, blockerItems, "04-question", "unresolved-question")
	findBlocker(t, blockerItems, "05-unapproved", "plan-unapproved")
	findBlocker(t, blockerItems, "06-protected", "policy-denied")
	findBlocker(t, blockerItems, "07-malformed", "parse-error")
	findBlocker(t, blockerItems, "09-secret", "secret-unavailable")
	var queueRows, taskDefs int
	if err := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM delivery_queue WHERE project_id='queue-proj' AND source_revision=$1),(SELECT count(*) FROM task_definitions)`, r1).Scan(&queueRows, &taskDefs); err != nil || queueRows != 7 || taskDefs != 0 {
		t.Fatalf("initial projections queue=%d taskDefs=%d err=%v", queueRows, taskDefs, err)
	}
	var baseState, baseReason, depState, depReason string
	if err := db.QueryRow(ctx, `SELECT state,reason FROM delivery_queue WHERE project_id='queue-proj' AND source_revision=$1 AND change_id='01-base'`, r1).Scan(&baseState, &baseReason); err != nil || baseState != "waiting" || baseReason != "" {
		t.Fatalf("base queue state = %s/%s err=%v", baseState, baseReason, err)
	}
	if err := db.QueryRow(ctx, `SELECT state,reason FROM delivery_queue WHERE project_id='queue-proj' AND source_revision=$1 AND change_id='02-dependent'`, r1).Scan(&depState, &depReason); err != nil || depState != "blocked" || !strings.Contains(depReason, "dependency not delivered") {
		t.Fatalf("dependent queue state = %s/%s err=%v", depState, depReason, err)
	}

	// Duplicate scan on the same revision is idempotent.
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-proj/scan", map[string]string{"revision": r1}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("duplicate scan status %d: %s", rec.Code, rec.Body.String())
	}
	var scanCount, changeCount, taskCount, blockerCount, queueCount int
	if err := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM project_scans WHERE project_id='queue-proj' AND source_revision=$1),(SELECT count(*) FROM project_changes WHERE project_id='queue-proj' AND source_revision=$1),(SELECT count(*) FROM project_tasks WHERE project_id='queue-proj' AND source_revision=$1),(SELECT count(*) FROM project_blockers WHERE project_id='queue-proj' AND status='open'),(SELECT count(*) FROM delivery_queue WHERE project_id='queue-proj' AND source_revision=$1)`, r1).Scan(&scanCount, &changeCount, &taskCount, &blockerCount, &queueCount); err != nil || scanCount != 1 || changeCount != 8 || queueCount != 7 || blockerCount < 7 {
		t.Fatalf("duplicate scan counts scans=%d changes=%d tasks=%d blockers=%d queue=%d err=%v", scanCount, changeCount, taskCount, blockerCount, queueCount, err)
	}

	// Queue dispatch creates one job for the eligible change only, through the existing task/job path.
	dispatch := adminCall(t, app, http.MethodPost, "/v1/projects/queue-proj/queue/dispatch", map[string]string{}, cookie, csrf)
	if dispatch.Code != http.StatusOK {
		t.Fatalf("dispatch status %d: %s", dispatch.Code, dispatch.Body.String())
	}
	dispatchBody := decodeObject(t, dispatch)["dispatch"].(map[string]any)
	created := dispatchBody["created"].([]any)
	if len(created) != 1 || created[0].(map[string]any)["changeId"] != "01-base" {
		t.Fatalf("dispatch created = %v", created)
	}
	var definitionRaw []byte
	if err := db.QueryRow(ctx, `SELECT definition FROM task_definitions`).Scan(&definitionRaw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(definitionRaw), "protectedPathAuthorizations") {
		t.Fatalf("queue-created task definition contains protected path authorizations: %s", definitionRaw)
	}
	var definition map[string]any
	if err := json.Unmarshal(definitionRaw, &definition); err != nil || definition["workloadKind"] != "development" || definition["changeId"] != "01-base" {
		t.Fatalf("queued task definition = %s err=%v", definitionRaw, err)
	}

	// Resolve the question blocker as a human; rescan on the same revision keeps it resolved and unblocks it.
	questionBlocker := findBlocker(t, blockerItems, "04-question", "unresolved-question")
	resolve := adminCall(t, app, http.MethodPost, "/v1/projects/queue-proj/blockers/"+questionBlocker["id"].(string)+"/resolve", map[string]string{"resolution": "answered by maintainer"}, cookie, csrf)
	if resolve.Code != http.StatusOK {
		t.Fatalf("resolve blocker status %d: %s", resolve.Code, resolve.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-proj/scan", map[string]string{"revision": r1}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("rescan status %d: %s", rec.Code, rec.Body.String())
	}
	var resolvedStatus, resolvedBy string
	if err := db.QueryRow(ctx, `SELECT status,coalesce(resolved_by,'') FROM project_blockers WHERE id=$1`, questionBlocker["id"]).Scan(&resolvedStatus, &resolvedBy); err != nil || resolvedStatus != "resolved" || resolvedBy != "admin" {
		t.Fatalf("resolved blocker = %s/%s err=%v", resolvedStatus, resolvedBy, err)
	}
	var questionState string
	if err := db.QueryRow(ctx, `SELECT state FROM delivery_queue WHERE project_id='queue-proj' AND source_revision=$1 AND change_id='04-question'`, r1).Scan(&questionState); err != nil || questionState != "waiting" {
		t.Fatalf("question change state after human resolution = %s err=%v", questionState, err)
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-proj/queue/dispatch", map[string]string{}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("second dispatch status %d: %s", rec.Code, rec.Body.String())
	}
	var questionJob string
	if err := db.QueryRow(ctx, `SELECT coalesce(job_id,'') FROM delivery_queue WHERE project_id='queue-proj' AND source_revision=$1 AND change_id='04-question'`, r1).Scan(&questionJob); err != nil || questionJob == "" {
		t.Fatalf("question change did not get a job after resolution: %q err=%v", questionJob, err)
	}

	// Supplying the secret resolves the secret blocker on the next rescan.
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-proj/secrets", map[string]any{"name": "external-api", "value": "secret-value-never-shown"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create secret status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-proj/scan", map[string]string{"revision": r1}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("secret rescan status %d: %s", rec.Code, rec.Body.String())
	}
	if err := db.QueryRow(ctx, `SELECT state FROM delivery_queue WHERE project_id='queue-proj' AND source_revision=$1 AND change_id='09-secret'`, r1).Scan(&questionState); err != nil || questionState != "waiting" {
		t.Fatalf("secret change state after secret creation = %s err=%v", questionState, err)
	}

	// Source revision change marks old projections stale, updates task checkboxes and closes rescan-resolved blockers.
	fake.setHead(r2)
	scan2 := adminCall(t, app, http.MethodPost, "/v1/projects/queue-proj/scan", map[string]string{}, cookie, csrf)
	if scan2.Code != http.StatusOK {
		t.Fatalf("r2 scan status %d: %s", scan2.Code, scan2.Body.String())
	}
	var oldStale, newStale bool
	if err := db.QueryRow(ctx, `SELECT stale FROM project_changes WHERE project_id='queue-proj' AND source_revision=$1 AND change_id='01-base'`, r1).Scan(&oldStale); err != nil || !oldStale {
		t.Fatalf("old projection stale = %v err=%v", oldStale, err)
	}
	if err := db.QueryRow(ctx, `SELECT stale FROM project_changes WHERE project_id='queue-proj' AND source_revision=$1 AND change_id='01-base'`, r2).Scan(&newStale); err != nil || newStale {
		t.Fatalf("new projection stale = %v err=%v", newStale, err)
	}
	var checked bool
	if err := db.QueryRow(ctx, `SELECT checked FROM project_tasks WHERE project_id='queue-proj' AND source_revision=$1 AND change_id='01-base'`, r2).Scan(&checked); err != nil || !checked {
		t.Fatalf("r2 task checkbox = %v err=%v", checked, err)
	}
	var missingState, questionResolvedStatus string
	if err := db.QueryRow(ctx, `SELECT state FROM delivery_queue WHERE project_id='queue-proj' AND source_revision=$1 AND change_id='02-dependent'`, r2).Scan(&missingState); err != nil || missingState != "waiting" {
		t.Fatalf("dependent state after base delivered = %s err=%v", missingState, err)
	}
	if err := db.QueryRow(ctx, `SELECT status FROM project_blockers WHERE project_id='queue-proj' AND change_id='03-missing' AND kind='missing-artifact' AND reason='missing artifact: design'`).Scan(&questionResolvedStatus); err != nil || questionResolvedStatus != "resolved" {
		t.Fatalf("missing artifact blocker not closed: %s err=%v", questionResolvedStatus, err)
	}
	// The same question reappearing on a new revision reopens the same stable blocker row.
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-proj/scan", map[string]string{"revision": r3}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("r3 scan status %d: %s", rec.Code, rec.Body.String())
	}
	var reopenedStatus string
	if err := db.QueryRow(ctx, `SELECT status FROM project_blockers WHERE id=$1`, questionBlocker["id"]).Scan(&reopenedStatus); err != nil || reopenedStatus != "open" {
		t.Fatalf("question blocker reopen status = %s err=%v", reopenedStatus, err)
	}

	// Incompatible model capability blocks queueing without creating a job.
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody("queue-badmodel", "https://example.invalid/fixture/bad", r1), cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("badmodel project status %d: %s", rec.Code, rec.Body.String())
	}
	configureQueueModel(t, app, cookie, csrf, "queue-badmodel", "queue-weak-model", []string{"tool-use"})
	fake.mu.Lock()
	fake.revisions[r1]["openspec/changes/10-incompatible/proposal.md"] = "# Incompatible\n"
	fake.revisions[r1]["openspec/changes/10-incompatible/design.md"] = "# Design\n"
	fake.revisions[r1]["openspec/changes/10-incompatible/tasks.md"] = "- [ ] 1.1 Task\n"
	fake.revisions[r1]["openspec/changes/10-incompatible/specs/capability/spec.md"] = "# Spec\n"
	fake.revisions[r1]["openspec/changes/10-incompatible/plan-approval.yaml"] = "apiVersion: platform/v1alpha1\nkind: PlanApproval\nchange: 10-incompatible\napprovedBy: human-reviewer\napprovedAt: \"2026-12-16T12:00:00Z\"\n"
	fake.mu.Unlock()
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-badmodel/scan", map[string]string{"revision": r1}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("badmodel scan status %d: %s", rec.Code, rec.Body.String())
	}
	var capabilityReason string
	if err := db.QueryRow(ctx, `SELECT reason FROM project_blockers WHERE project_id='queue-badmodel' AND kind='capability-unavailable' AND status='open'`).Scan(&capabilityReason); err != nil || !strings.Contains(capabilityReason, "model lacks capabilities") {
		t.Fatalf("capability blocker reason = %q err=%v", capabilityReason, err)
	}
	badDispatch := adminCall(t, app, http.MethodPost, "/v1/projects/queue-badmodel/queue/dispatch", map[string]string{}, cookie, csrf)
	if badDispatch.Code != http.StatusOK || len(decodeObject(t, badDispatch)["dispatch"].(map[string]any)["created"].([]any)) != 0 {
		t.Fatalf("incompatible model dispatch = %d %s", badDispatch.Code, badDispatch.Body.String())
	}
	// Queue visibility explains why nothing ran and never exposes secret values.
	board := adminCall(t, app, http.MethodGet, "/v1/projects/queue-proj/queue", nil, cookie, "")
	if board.Code != http.StatusOK || strings.Contains(board.Body.String(), "secret-value-never-shown") || !strings.Contains(board.Body.String(), "blockers") || !strings.Contains(board.Body.String(), "nextEligibleChange") {
		t.Fatalf("unsafe or incomplete queue board: %d %s", board.Code, board.Body.String())
	}
	page := adminCall(t, app, http.MethodGet, "/console", nil, cookie, "")
	script := adminCall(t, app, http.MethodGet, "/assets/console.js", nil, cookie, "")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Change delivery queue") || !strings.Contains(page.Body.String(), "queue-board") || script.Code != http.StatusOK || !strings.Contains(script.Body.String(), "renderQueueBoard") {
		t.Fatalf("console queue UI missing: page=%d script=%d", page.Code, script.Code)
	}
}

type forgejoStub struct {
	mu          sync.Mutex
	server      *httptest.Server
	repo        string
	pulls       map[int64]*forgejo.Pull
	nextNumber  int64
	branchHeads map[string]string
	reviews     map[int64][]forgejo.Review
	statuses    map[string][]forgejo.Status
	protection  forgejo.Protection
	mergeCalls  int
	mergeBodies []map[string]any
}

func newForgejoStub(t *testing.T) *forgejoStub {
	t.Helper()
	stub := &forgejoStub{
		repo: "fixture/repo", pulls: map[int64]*forgejo.Pull{}, nextNumber: 1,
		branchHeads: map[string]string{}, reviews: map[int64][]forgejo.Review{}, statuses: map[string][]forgejo.Status{},
		protection: forgejo.Protection{ApplyToAdmins: true, RequiredApprovals: 1, EnableStatusCheck: true, StatusCheckContexts: []string{"ci/test"}},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/fixture/repo/branch_protections/main", func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		_ = json.NewEncoder(w).Encode(stub.protection)
	})
	mux.HandleFunc("/api/v1/repos/fixture/repo/pulls", func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		if r.Method == http.MethodGet {
			list := []forgejo.Pull{}
			for _, pull := range stub.pulls {
				list = append(list, *pull)
			}
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		var in struct {
			Base  string `json:"base"`
			Head  string `json:"head"`
			Title string `json:"title"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			http.Error(w, "bad", 400)
			return
		}
		pull := forgejo.Pull{Number: stub.nextNumber, Draft: true}
		pull.Head.Ref = in.Head
		pull.Head.SHA = stub.branchHeads[in.Head]
		if pull.Head.SHA == "" {
			http.Error(w, "missing branch head", 500)
			return
		}
		stub.nextNumber++
		stub.pulls[pull.Number] = &pull
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(pull)
	})
	mux.HandleFunc("/api/v1/repos/fixture/repo/pulls/", func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		rest := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/fixture/repo/pulls/")
		parts := strings.Split(rest, "/")
		var number int64
		if _, err := fmt.Sscanf(parts[0], "%d", &number); err != nil {
			http.NotFound(w, r)
			return
		}
		pull := stub.pulls[number]
		if pull == nil {
			http.NotFound(w, r)
			return
		}
		if len(parts) == 1 && r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(pull)
			return
		}
		if len(parts) >= 2 && parts[1] == "reviews" {
			if r.Method == http.MethodPost {
				var review forgejo.Review
				_ = json.NewDecoder(r.Body).Decode(&review)
				review.CommitID = pull.Head.SHA
				stub.reviews[number] = append(stub.reviews[number], review)
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(review)
				return
			}
			_ = json.NewEncoder(w).Encode(stub.reviews[number])
			return
		}
		if len(parts) >= 2 && parts[1] == "merge" && r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			stub.mergeCalls++
			stub.mergeBodies = append(stub.mergeBodies, body)
			if body["head_commit_id"] != pull.Head.SHA {
				http.Error(w, "head mismatch", http.StatusConflict)
				return
			}
			pull.Merged = true
			pull.MergeCommitSHA = strings.Repeat("f", 40)
			_ = json.NewEncoder(w).Encode(map[string]any{})
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/api/v1/repos/fixture/repo/statuses/", func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		if r.Method == http.MethodPost {
			var status forgejo.Status
			_ = json.NewDecoder(r.Body).Decode(&status)
			sha := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/fixture/repo/statuses/")
			status.ID = int64(len(stub.statuses[sha]) + 1)
			stub.statuses[sha] = append(stub.statuses[sha], status)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(status)
			return
		}
		sha := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/fixture/repo/statuses/")
		_ = json.NewEncoder(w).Encode(stub.statuses[sha])
	})
	stub.server = httptest.NewServer(mux)
	t.Cleanup(stub.server.Close)
	return stub
}

func queueWorker(t *testing.T, app http.Handler, cookie *http.Cookie, csrf string) (string, string) {
	t.Helper()
	created := adminCall(t, app, http.MethodPost, "/v1/workers", map[string]string{}, cookie, csrf)
	if created.Code != http.StatusCreated {
		t.Fatalf("create worker status %d: %s", created.Code, created.Body.String())
	}
	body := decodeObject(t, created)
	id := body["id"].(string)
	token := body["workerToken"].(string)
	register := workerCall(t, app, http.MethodPost, "/v1/workers/"+id+"/register", token, map[string]any{"capabilities": map[string]string{"runtime": "opencode", "profile": "disposable-fixture", "environment": "nix-flake"}})
	if register.Code != http.StatusOK {
		t.Fatalf("register worker status %d: %s", register.Code, register.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/workers/"+id+"/active", map[string]string{}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("activate worker status %d: %s", rec.Code, rec.Body.String())
	}
	return id, token
}

func TestPostgresChangeQueueDeliveryMergeContinuationAndIdempotency(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	stub := newForgejoStub(t)
	cfg, _ := privateKeyConfig(t)
	cfg.ForgejoURL = stub.server.URL
	cfg.ForgejoAuthorization = "token fixture"
	cfg.ForgejoCIContext = "ci/test"
	cfg.ForgejoCommitName = "Fixture Service"
	cfg.ForgejoCommitEmail = "service@example.invalid"
	cfg.ForgejoWebhookSecret = "webhook-secret-value"
	const r1 = "1111111111111111111111111111111111111111"
	const r2 = "2222222222222222222222222222222222222222"
	const r3 = "3333333333333333333333333333333333333333"
	fake := &fakeQueueSource{head: r1, revisions: map[string]map[string]string{}}
	first := changeFiles("01-first", "# First\n", "- [ ] 1.1 First task\n")
	second := changeFiles("02-second", "# Second\n", "- [ ] 2.1 Second task <!-- agent-platform-task: dependsOn=01-first -->\n")
	addRevision(fake, r1, map[string]map[string]string{"01-first": first, "02-second": second}, 1)
	archivedFirst := map[string]string{}
	for name, content := range first {
		archivedFirst[name] = content
	}
	addRevision(fake, r2, map[string]map[string]string{
		"archive/2026-12-16-01-first": archivedFirst,
		"02-second":                   second,
	}, 1)
	addRevision(fake, r3, map[string]map[string]string{
		"archive/2026-12-16-01-first":  archivedFirst,
		"archive/2026-12-16-02-second": second,
	}, 1)

	app := newAPIWithQueueSource(db, cfg, fake)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody("queue-delivery", stub.server.URL+"/fixture/repo", r1), cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create delivery project status %d: %s", rec.Code, rec.Body.String())
	}
	configureQueueModel(t, app, cookie, csrf, "queue-delivery", "queue-model", []string{"coding", "tool-use", "structured-output"})
	workerID, workerToken := queueWorker(t, app, cookie, csrf)
	_ = workerID

	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-delivery/scan", map[string]string{"revision": r1}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("scan status %d: %s", rec.Code, rec.Body.String())
	}
	dispatch := adminCall(t, app, http.MethodPost, "/v1/projects/queue-delivery/queue/dispatch", map[string]string{}, cookie, csrf)
	if dispatch.Code != http.StatusOK {
		t.Fatalf("dispatch status %d: %s", dispatch.Code, dispatch.Body.String())
	}
	created := decodeObject(t, dispatch)["dispatch"].(map[string]any)["created"].([]any)
	if len(created) != 1 || created[0].(map[string]any)["changeId"] != "01-first" {
		t.Fatalf("first dispatch created = %v", created)
	}
	job1 := created[0].(map[string]any)["jobId"].(string)
	claimRec := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/claim", workerToken, map[string]any{})
	if claimRec.Code != http.StatusOK {
		t.Fatalf("claim status %d: %s", claimRec.Code, claimRec.Body.String())
	}
	claimBody := decodeObject(t, claimRec)
	if claimBody["jobId"] != job1 {
		t.Fatalf("claimed job = %v expected %s", claimBody["jobId"], job1)
	}
	attemptID := claimBody["attemptId"].(string)
	fencing := int64(claimBody["fencingToken"].(float64))
	head1 := strings.Repeat("a", 40)
	completed := workerCall(t, app, http.MethodPost, "/v1/attempts/"+attemptID+"/complete", workerToken, map[string]any{"fencingToken": fencing, "exitStatus": 0, "result": map[string]any{"changedFiles": []string{}, "headCommit": head1}})
	if completed.Code != http.StatusOK {
		t.Fatalf("complete status %d: %s", completed.Code, completed.Body.String())
	}
	var queueState string
	if err := db.QueryRow(ctx, `SELECT state FROM delivery_queue WHERE job_id=$1`, job1).Scan(&queueState); err != nil || queueState != "awaiting_review" {
		t.Fatalf("queue after completion = %s err=%v", queueState, err)
	}
	stub.mu.Lock()
	stub.branchHeads["ap-"+job1] = head1
	stub.mu.Unlock()
	published := adminCall(t, app, http.MethodPost, "/v1/jobs/"+job1+"/publish", map[string]any{"branch": "ap-" + job1, "headCommit": head1, "title": "First change"}, cookie, csrf)
	if published.Code != http.StatusCreated && published.Code != http.StatusOK {
		t.Fatalf("publish status %d: %s", published.Code, published.Body.String())
	}
	if err := db.QueryRow(ctx, `SELECT state FROM delivery_queue WHERE job_id=$1`, job1).Scan(&queueState); err != nil || queueState != "awaiting_review" {
		t.Fatalf("queue after publish = %s err=%v", queueState, err)
	}

	// Human approval boundary: queue/job merge refuses to merge without approval and nobody can self-approve as worker.
	earlyMerge := adminCall(t, app, http.MethodPost, "/v1/jobs/"+job1+"/merge", map[string]string{}, cookie, csrf)
	if earlyMerge.Code != http.StatusConflict || decodeObject(t, earlyMerge)["error"] != "integration_not_approved" {
		t.Fatalf("merge before approval = %d %s", earlyMerge.Code, earlyMerge.Body.String())
	}
	stub.mu.Lock()
	if stub.mergeCalls != 0 {
		t.Fatalf("Forgejo merge was called before human approval: %d", stub.mergeCalls)
	}
	stub.mu.Unlock()
	if rec := workerCall(t, app, http.MethodPost, "/v1/approvals", workerToken, map[string]any{"jobId": job1, "reviewedCommit": head1, "actorRef": "agent", "source": "api-human", "evidence": map[string]any{}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("worker self-approval status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/approvals", map[string]any{"jobId": job1, "reviewedCommit": head1, "actorRef": "human-reviewer", "source": "api-human", "evidence": map[string]any{}}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("human approval status %d: %s", rec.Code, rec.Body.String())
	}
	stub.mu.Lock()
	stub.reviews[1] = []forgejo.Review{{State: "APPROVED", CommitID: head1}}
	stub.statuses[head1] = []forgejo.Status{{ID: 1, Context: "ci/test", State: "success", TargetURL: "/fixture/repo/actions/runs/1"}}
	stub.mu.Unlock()
	reconciled := adminCall(t, app, http.MethodPost, "/v1/jobs/"+job1+"/reconcile", map[string]any{}, cookie, csrf)
	if reconciled.Code != http.StatusOK || decodeObject(t, reconciled)["integrationState"] != "approved" {
		t.Fatalf("reconcile approved status %d: %s", reconciled.Code, reconciled.Body.String())
	}
	if err := db.QueryRow(ctx, `SELECT state FROM delivery_queue WHERE job_id=$1`, job1).Scan(&queueState); err != nil || queueState != "approved" {
		t.Fatalf("queue after approval = %s err=%v", queueState, err)
	}
	// Queue merge cannot bypass branch protection even with approval and CI present.
	stub.mu.Lock()
	stub.protection.ApplyToAdmins = false
	stub.mu.Unlock()
	unprotected := adminCall(t, app, http.MethodPost, "/v1/jobs/"+job1+"/merge", map[string]string{}, cookie, csrf)
	if unprotected.Code != http.StatusConflict || decodeObject(t, unprotected)["error"] != "forgejo_protection_unverified" {
		t.Fatalf("merge without branch protection = %d %s", unprotected.Code, unprotected.Body.String())
	}
	stub.mu.Lock()
	if stub.mergeCalls != 0 {
		t.Fatalf("Forgejo merge called without verified branch protection: %d", stub.mergeCalls)
	}
	stub.protection.ApplyToAdmins = true
	stub.mu.Unlock()

	// Authorized merge records delivery, rescans the new stable revision and queues the next change once.
	fake.setHead(r2)
	merged := adminCall(t, app, http.MethodPost, "/v1/jobs/"+job1+"/merge", map[string]string{}, cookie, csrf)
	if merged.Code != http.StatusOK || decodeObject(t, merged)["merged"] != true {
		t.Fatalf("merge status %d: %s", merged.Code, merged.Body.String())
	}
	mergedBody := decodeObject(t, merged)
	continuation, ok := mergedBody["continuation"].(map[string]any)
	if !ok {
		t.Fatalf("merge response missing continuation: %s", merged.Body.String())
	}
	nextDispatch := continuation["dispatch"].(map[string]any)
	nextCreated := nextDispatch["created"].([]any)
	if len(nextCreated) != 1 || nextCreated[0].(map[string]any)["changeId"] != "02-second" {
		t.Fatalf("post-merge continuation created = %v", nextCreated)
	}
	job2 := nextCreated[0].(map[string]any)["jobId"].(string)
	var deliveredAt *time.Time
	if err := db.QueryRow(ctx, `SELECT state,delivered_at FROM delivery_queue WHERE job_id=$1`, job1).Scan(&queueState, &deliveredAt); err != nil || queueState != "delivered" || deliveredAt == nil {
		t.Fatalf("merged queue item = %s/%v err=%v", queueState, deliveredAt, err)
	}
	// Duplicate merge reconciliation does not create duplicate next jobs.
	repeat := adminCall(t, app, http.MethodPost, "/v1/jobs/"+job1+"/reconcile", map[string]any{}, cookie, csrf)
	if repeat.Code != http.StatusOK || decodeObject(t, repeat)["integrationState"] != "merged" {
		t.Fatalf("repeat reconcile = %d %s", repeat.Code, repeat.Body.String())
	}
	var job2Count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM delivery_queue WHERE project_id='queue-delivery' AND change_id='02-second' AND job_id IS NOT NULL`).Scan(&job2Count); err != nil || job2Count != 1 {
		t.Fatalf("duplicate continuation created %d jobs for 02-second err=%v", job2Count, err)
	}

	// Crash between external merge and DB commit: pull is merged externally before reconcile; one delivery is recorded.
	claim2 := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/claim", workerToken, map[string]any{})
	if claim2.Code != http.StatusOK || decodeObject(t, claim2)["jobId"] != job2 {
		t.Fatalf("claim second job = %d %s", claim2.Code, claim2.Body.String())
	}
	claim2Body := decodeObject(t, claim2)
	attempt2 := claim2Body["attemptId"].(string)
	fencing2 := int64(claim2Body["fencingToken"].(float64))
	head2 := strings.Repeat("b", 40)
	complete2 := workerCall(t, app, http.MethodPost, "/v1/attempts/"+attempt2+"/complete", workerToken, map[string]any{"fencingToken": fencing2, "exitStatus": 0, "result": map[string]any{"changedFiles": []string{}, "headCommit": head2}})
	if complete2.Code != http.StatusOK {
		t.Fatalf("complete second status %d: %s", complete2.Code, complete2.Body.String())
	}
	stub.mu.Lock()
	stub.branchHeads["ap-"+job2] = head2
	stub.mu.Unlock()
	publish2 := adminCall(t, app, http.MethodPost, "/v1/jobs/"+job2+"/publish", map[string]any{"branch": "ap-" + job2, "headCommit": head2, "title": "Second change"}, cookie, csrf)
	if publish2.Code != http.StatusCreated && publish2.Code != http.StatusOK {
		t.Fatalf("publish second status %d: %s", publish2.Code, publish2.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/approvals", map[string]any{"jobId": job2, "reviewedCommit": head2, "actorRef": "human-reviewer", "source": "api-human", "evidence": map[string]any{}}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("second approval status %d: %s", rec.Code, rec.Body.String())
	}
	stub.mu.Lock()
	stub.reviews[2] = []forgejo.Review{{State: "APPROVED", CommitID: head2}}
	stub.statuses[head2] = []forgejo.Status{{ID: 1, Context: "ci/test", State: "success", TargetURL: "/fixture/repo/actions/runs/2"}}
	// Simulate a human/external merge that occurred before the control plane recorded it.
	for _, pull := range stub.pulls {
		if pull.Head.SHA == head2 {
			pull.Merged = true
			pull.MergeCommitSHA = strings.Repeat("e", 40)
		}
	}
	stub.mu.Unlock()
	fake.setHead(r3)
	reconcile2 := adminCall(t, app, http.MethodPost, "/v1/jobs/"+job2+"/reconcile", map[string]any{}, cookie, csrf)
	if reconcile2.Code != http.StatusOK || decodeObject(t, reconcile2)["integrationState"] != "merged" {
		t.Fatalf("external merge reconcile status %d: %s", reconcile2.Code, reconcile2.Body.String())
	}
	var deliveredCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM delivery_queue WHERE project_id='queue-delivery' AND state='delivered' AND delivered_at IS NOT NULL`).Scan(&deliveredCount); err != nil || deliveredCount != 2 {
		t.Fatalf("delivered records = %d err=%v", deliveredCount, err)
	}
	reconcileAgain := adminCall(t, app, http.MethodPost, "/v1/jobs/"+job2+"/reconcile", map[string]any{}, cookie, csrf)
	if reconcileAgain.Code != http.StatusOK || decodeObject(t, reconcileAgain)["integrationState"] != "merged" {
		t.Fatalf("duplicate external merge reconcile = %d %s", reconcileAgain.Code, reconcileAgain.Body.String())
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM delivery_queue WHERE project_id='queue-delivery' AND state='delivered'`).Scan(&deliveredCount); err != nil || deliveredCount != 2 {
		t.Fatalf("duplicate external merge changed delivered records = %d err=%v", deliveredCount, err)
	}

	// Duplicate webhook delivery is deduplicated by source and event ID.
	body := []byte(`{"ref":"refs/heads/main","after":"` + r2 + `"}`)
	mac := hmac.New(sha256.New, []byte(cfg.ForgejoWebhookSecret))
	_, _ = mac.Write(body)
	deliver := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/events/forgejo", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forgejo-Delivery", "delivery-1")
		req.Header.Set("X-Forgejo-Signature", hex.EncodeToString(mac.Sum(nil)))
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	if rec := deliver(); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "recorded") {
		t.Fatalf("first webhook status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := deliver(); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "duplicate") {
		t.Fatalf("duplicate webhook status %d: %s", rec.Code, rec.Body.String())
	}
	var webhookRows int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM event_inbox WHERE source='forgejo' AND event_id='delivery-1'`).Scan(&webhookRows); err != nil || webhookRows != 1 {
		t.Fatalf("webhook inbox rows = %d err=%v", webhookRows, err)
	}
}

func TestPostgresChangeQueueFailureStopsWithoutSkipping(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	cfg.ForgejoURL = "https://example.invalid"
	cfg.ForgejoAuthorization = "token fixture"
	cfg.ForgejoCommitName = "Fixture Service"
	cfg.ForgejoCommitEmail = "service@example.invalid"
	const r1 = "4444444444444444444444444444444444444444"
	fake := &fakeQueueSource{head: r1, revisions: map[string]map[string]string{}}
	addRevision(fake, r1, map[string]map[string]string{
		"01-failing": changeFiles("01-failing", "# Failing\n", "- [ ] 1.1 Failing task\n"),
		"02-other":   changeFiles("02-other", "# Other\n", "- [ ] 2.1 Independent task\n"),
	}, 1)
	app := newAPIWithQueueSource(db, cfg, fake)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody("queue-fail", "https://example.invalid/fixture/repo", r1), cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create fail project status %d: %s", rec.Code, rec.Body.String())
	}
	configureQueueModel(t, app, cookie, csrf, "queue-fail", "queue-model", []string{"coding", "tool-use", "structured-output"})
	workerID, workerToken := queueWorker(t, app, cookie, csrf)
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-fail/scan", map[string]string{"revision": r1}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("scan status %d: %s", rec.Code, rec.Body.String())
	}
	dispatch := adminCall(t, app, http.MethodPost, "/v1/projects/queue-fail/queue/dispatch", map[string]string{}, cookie, csrf)
	if dispatch.Code != http.StatusOK {
		t.Fatalf("dispatch status %d: %s", dispatch.Code, dispatch.Body.String())
	}
	created := decodeObject(t, dispatch)["dispatch"].(map[string]any)["created"].([]any)
	if len(created) != 1 || created[0].(map[string]any)["changeId"] != "01-failing" {
		t.Fatalf("first dispatch created = %v", created)
	}
	var approvalRows int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM approvals`).Scan(&approvalRows); err != nil || approvalRows != 0 {
		t.Fatalf("queue created human approvals: %d err=%v", approvalRows, err)
	}
	jobID := created[0].(map[string]any)["jobId"].(string)
	claim := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/claim", workerToken, map[string]any{})
	if claim.Code != http.StatusOK {
		t.Fatalf("claim status %d: %s", claim.Code, claim.Body.String())
	}
	claimBody := decodeObject(t, claim)
	complete := workerCall(t, app, http.MethodPost, "/v1/attempts/"+claimBody["attemptId"].(string)+"/complete", workerToken, map[string]any{"fencingToken": claimBody["fencingToken"], "exitStatus": 1, "result": map[string]any{"changedFiles": []string{}}})
	if complete.Code != http.StatusOK || decodeObject(t, complete)["executionState"] != "failed" {
		t.Fatalf("failed completion status %d: %s", complete.Code, complete.Body.String())
	}
	var queueState, queueReason, blockerKind string
	if err := db.QueryRow(ctx, `SELECT state,reason FROM delivery_queue WHERE job_id=$1`, jobID).Scan(&queueState, &queueReason); err != nil || queueState != "stopped" || !strings.Contains(queueReason, "validation-failed") {
		t.Fatalf("failed queue item = %s/%s err=%v", queueState, queueReason, err)
	}
	if err := db.QueryRow(ctx, `SELECT kind FROM project_blockers WHERE project_id='queue-fail' AND change_id='01-failing' AND status='open'`).Scan(&blockerKind); err != nil || blockerKind != "validation-failed" {
		t.Fatalf("failure blocker kind = %s err=%v", blockerKind, err)
	}
	again := adminCall(t, app, http.MethodPost, "/v1/projects/queue-fail/queue/dispatch", map[string]string{}, cookie, csrf)
	if again.Code != http.StatusOK {
		t.Fatalf("second dispatch status %d: %s", again.Code, again.Body.String())
	}
	secondDispatch := decodeObject(t, again)["dispatch"].(map[string]any)
	if secondDispatch["stopped"] != true || len(secondDispatch["created"].([]any)) != 0 {
		t.Fatalf("failure did not stop queue: %s", again.Body.String())
	}
	var otherJobs int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM delivery_queue WHERE project_id='queue-fail' AND change_id='02-other' AND job_id IS NOT NULL`).Scan(&otherJobs); err != nil || otherJobs != 0 {
		t.Fatalf("unrelated change was queued after failure: %d err=%v", otherJobs, err)
	}
}
