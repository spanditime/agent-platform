package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestPostgresContinuousSchedulingDAGRejectsCyclesAndMissingReferences(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	const r1 = "1111111111111111111111111111111111111111"
	fake := &fakeQueueSource{head: r1, revisions: map[string]map[string]string{}}
	addRevision(fake, r1, map[string]map[string]string{
		"01-cycle-a": changeFiles("01-cycle-a", "# Cycle A\n", "- [ ] 1.1 Task <!-- agent-platform-task: dependsOn=02-cycle-b -->\n"),
		"02-cycle-b": changeFiles("02-cycle-b", "# Cycle B\n", "- [ ] 2.1 Task <!-- agent-platform-task: dependsOn=01-cycle-a -->\n"),
		"03-missing": changeFiles("03-missing", "# Missing\n", "- [ ] 3.1 Task <!-- agent-platform-task: dependsOn=99-absent -->\n"),
		"04-ok":      changeFiles("04-ok", "# OK\n", "- [ ] 4.1 Task\n"),
	}, 1)
	app := newAPIWithQueueSource(db, cfg, fake)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody("queue-dag", "https://example.invalid/fixture/dag", r1), cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create project status %d: %s", rec.Code, rec.Body.String())
	}
	configureQueueModel(t, app, cookie, csrf, "queue-dag", "dag-model", []string{"coding", "tool-use", "structured-output"})
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-dag/scan", map[string]string{"revision": r1}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("scan status %d: %s", rec.Code, rec.Body.String())
	}
	var cycleCount, missingCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM project_blockers WHERE project_id='queue-dag' AND kind='dependency-cycle' AND status='open'`).Scan(&cycleCount); err != nil || cycleCount == 0 {
		t.Fatalf("dependency-cycle blockers = %d err=%v", cycleCount, err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM project_blockers WHERE project_id='queue-dag' AND change_id='03-missing' AND kind='dependency-missing' AND status='open'`).Scan(&missingCount); err != nil || missingCount == 0 {
		t.Fatalf("dependency-missing blockers = %d err=%v", missingCount, err)
	}
	for _, changeID := range []string{"01-cycle-a", "02-cycle-b", "03-missing"} {
		var state string
		if err := db.QueryRow(ctx, `SELECT state FROM delivery_queue WHERE project_id='queue-dag' AND source_revision=$1 AND change_id=$2`, r1, changeID).Scan(&state); err != nil || state != "blocked" {
			t.Fatalf("%s queue state = %q err=%v", changeID, state, err)
		}
	}
	dispatch := adminCall(t, app, http.MethodPost, "/v1/projects/queue-dag/queue/dispatch", map[string]string{}, cookie, csrf)
	if dispatch.Code != http.StatusOK {
		t.Fatalf("dispatch status %d: %s", dispatch.Code, dispatch.Body.String())
	}
	created := decodeObject(t, dispatch)["dispatch"].(map[string]any)["created"].([]any)
	if len(created) != 1 || created[0].(map[string]any)["changeId"] != "04-ok" {
		t.Fatalf("dispatch created = %v", created)
	}
	var forbiddenJobs int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM delivery_queue WHERE project_id='queue-dag' AND change_id IN ('01-cycle-a','02-cycle-b','03-missing') AND job_id IS NOT NULL`).Scan(&forbiddenJobs); err != nil || forbiddenJobs != 0 {
		t.Fatalf("cycle/missing change got a job: %d err=%v", forbiddenJobs, err)
	}
	var feedbackRows int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM event_outbox WHERE kind='blocker.created'`).Scan(&feedbackRows); err != nil || feedbackRows == 0 {
		t.Fatalf("blocker feedback rows = %d err=%v", feedbackRows, err)
	}
}

func TestPostgresContinuousSchedulingQuotasFairnessAndN8NFeedback(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	var mu sync.Mutex
	delivered := []map[string]any{}
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event map[string]any
		_ = json.NewDecoder(r.Body).Decode(&event)
		mu.Lock()
		delivered = append(delivered, event)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer stub.Close()
	cfg, _ := privateKeyConfig(t)
	cfg.N8NWebhookURL = stub.URL
	const r1 = "1111111111111111111111111111111111111111"
	const r2 = "2222222222222222222222222222222222222222"
	fake := &fakeQueueSource{head: r1, revisions: map[string]map[string]string{}}
	addRevision(fake, r1, map[string]map[string]string{
		"01-task": changeFiles("01-task", "# Task\n", "- [ ] 1.1 Do work\n"),
	}, 2)
	addRevision(fake, r2, map[string]map[string]string{
		"01-incomplete": {"proposal.md": "# Incomplete\n", "tasks.md": "- [ ] 1.1 Task\n"},
	}, 1)
	app := newAPIWithQueueSource(db, cfg, fake)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key status %d: %s", rec.Code, rec.Body.String())
	}
	for _, projectID := range []string{"queue-a", "queue-b"} {
		if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody(projectID, "https://example.invalid/fixture/"+projectID, r1), cookie, csrf); rec.Code != http.StatusCreated {
			t.Fatalf("create %s status %d: %s", projectID, rec.Code, rec.Body.String())
		}
		configureQueueModel(t, app, cookie, csrf, projectID, projectID+"-model", []string{"coding", "tool-use", "structured-output"})
		if rec := adminCall(t, app, http.MethodPost, "/v1/projects/"+projectID+"/scan", map[string]string{"revision": r1}, cookie, csrf); rec.Code != http.StatusOK {
			t.Fatalf("scan %s status %d: %s", projectID, rec.Code, rec.Body.String())
		}
	}
	// Global quota of 2 active attempts with 1 reserved: only 1 queue slot usable.
	if rec := adminCall(t, app, http.MethodPut, "/v1/scheduling/global", map[string]any{"maxActiveAttempts": 2, "reservedCapacity": 1}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("put global policy status %d: %s", rec.Code, rec.Body.String())
	}
	dispatchAll := func() []map[string]any {
		t.Helper()
		rec := adminCall(t, app, http.MethodPost, "/v1/queue/dispatch", map[string]string{}, cookie, csrf)
		if rec.Code != http.StatusOK {
			t.Fatalf("dispatch all status %d: %s", rec.Code, rec.Body.String())
		}
		raw := decodeObject(t, rec)["projects"].([]any)
		out := make([]map[string]any, 0, len(raw))
		for _, item := range raw {
			out = append(out, item.(map[string]any))
		}
		return out
	}
	countCreated := func(results []map[string]any) (int, []string) {
		total := 0
		projects := []string{}
		for _, result := range results {
			created := result["created"].([]any)
			if len(created) > 0 {
				total += len(created)
				projects = append(projects, result["projectId"].(string))
			}
		}
		return total, projects
	}
	first := dispatchAll()
	total, projects := countCreated(first)
	if total != 1 || len(projects) != 1 || projects[0] != "queue-a" {
		t.Fatalf("first global dispatch created=%d projects=%v results=%v", total, projects, first)
	}
	foundQuotaStop := false
	for _, result := range first {
		if result["projectId"] == "queue-b" && result["stopped"] == true && strings.Contains(result["reason"].(string), "quota") {
			foundQuotaStop = true
		}
	}
	if !foundQuotaStop {
		t.Fatalf("queue-b was not stopped by quota: %v", first)
	}
	// Global quota exhausted: no second slot while queue-a's item stays active.
	second := dispatchAll()
	if total, _ := countCreated(second); total != 0 {
		t.Fatalf("second global dispatch created %d jobs under exhausted quota: %v", total, second)
	}
	// Release queue-a's slot (terminal delivered state); fairness selects queue-b next.
	var jobA string
	if err := db.QueryRow(ctx, `SELECT job_id FROM delivery_queue WHERE project_id='queue-a' AND job_id IS NOT NULL`).Scan(&jobA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE delivery_queue SET state='delivered',delivered_at=now() WHERE job_id=$1`, jobA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE jobs SET execution_state='implemented' WHERE id=$1`, jobA); err != nil {
		t.Fatal(err)
	}
	third := dispatchAll()
	total, projects = countCreated(third)
	if total != 1 || len(projects) != 1 || projects[0] != "queue-b" {
		t.Fatalf("post-release fairness dispatch created=%d projects=%v results=%v", total, projects, third)
	}
	mu.Lock()
	gotDelivered := len(delivered)
	mu.Unlock()
	if gotDelivered == 0 {
		t.Fatal("n8n webhook received no feedback events")
	}
	var feedbackKinds []string
	rows, err := db.Query(ctx, `SELECT kind FROM event_outbox ORDER BY created_at`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var kind string
		if err := rows.Scan(&kind); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		feedbackKinds = append(feedbackKinds, kind)
	}
	rows.Close()
	foundDispatchFeedback := false
	for _, kind := range feedbackKinds {
		if kind == "task.dispatched" {
			foundDispatchFeedback = true
		}
	}
	if !foundDispatchFeedback {
		t.Fatalf("outbox feedback kinds = %v", feedbackKinds)
	}
	// n8n unavailable: a failing webhook URL must not block scanning.
	cfgDown := cfg
	cfgDown.N8NWebhookURL = "http://127.0.0.1:1"
	appDown := newAPIWithQueueSource(db, cfgDown, fake)
	if rec := adminCall(t, appDown, http.MethodPost, "/v1/projects", queueProjectBody("queue-down", "https://example.invalid/fixture/down", r2), cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create down project status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, appDown, http.MethodPost, "/v1/projects/queue-down/scan", map[string]string{"revision": r2}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("scan with unavailable n8n status %d: %s", rec.Code, rec.Body.String())
	}
}

func TestPostgresContinuousSchedulingPolicyAndCancelEndpoints(t *testing.T) {
	db, _ := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	cfg.ForgejoURL = "https://example.invalid"
	cfg.ForgejoAuthorization = "token fixture"
	cfg.ForgejoCommitName = "Fixture Service"
	cfg.ForgejoCommitEmail = "service@example.invalid"
	const r1 = "1111111111111111111111111111111111111111"
	fake := &fakeQueueSource{head: r1, revisions: map[string]map[string]string{}}
	addRevision(fake, r1, map[string]map[string]string{
		"01-task": changeFiles("01-task", "# Task\n", "- [ ] 1.1 Do work\n"),
	}, 2)
	app := newAPIWithQueueSource(db, cfg, fake)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody("queue-policy", "https://example.invalid/fixture/policy", r1), cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("create project status %d: %s", rec.Code, rec.Body.String())
	}
	configureQueueModel(t, app, cookie, csrf, "queue-policy", "policy-model", []string{"coding", "tool-use", "structured-output"})

	// Scheduling read endpoints and validation errors.
	if rec := adminCall(t, app, http.MethodGet, "/v1/scheduling/global", nil, cookie, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "default") {
		t.Fatalf("get global scheduling = %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodGet, "/v1/projects/queue-policy/scheduling", nil, cookie, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "project") {
		t.Fatalf("get project scheduling = %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodGet, "/v1/projects/missing/scheduling", nil, cookie, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("get missing scheduling = %d", rec.Code)
	}
	if rec := adminCall(t, app, http.MethodPut, "/v1/projects/missing/scheduling", map[string]any{"maxRetries": 1}, cookie, csrf); rec.Code != http.StatusNotFound {
		t.Fatalf("put missing scheduling = %d", rec.Code)
	}
	for name, body := range map[string]map[string]any{
		"max active":        {"maxActiveAttempts": 0},
		"max window":        {"maxAttemptsPerWindow": 0},
		"window seconds":    {"windowSeconds": 0},
		"max retries":       {"maxRetries": 99},
		"retry backoff":     {"retryBackoffSeconds": 9999999},
		"reserved capacity": {"maxActiveAttempts": 2, "reservedCapacity": 2},
	} {
		if rec := adminCall(t, app, http.MethodPut, "/v1/scheduling/global", body, cookie, csrf); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s policy status %d: %s", name, rec.Code, rec.Body.String())
		}
	}
	if rec := adminCall(t, app, http.MethodPut, "/v1/projects/queue-policy/scheduling", map[string]any{"maxActiveAttempts": 1, "maxAttemptsPerWindow": 1, "windowSeconds": 3600}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("put project policy status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPut, "/v1/scheduling/global", map[string]any{"maxAttemptsPerWindow": 1, "windowSeconds": 3600}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("put global window policy status %d: %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/projects/queue-policy/scan", map[string]string{"revision": r1}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("scan status %d: %s", rec.Code, rec.Body.String())
	}
	dispatch := adminCall(t, app, http.MethodPost, "/v1/projects/queue-policy/queue/dispatch", map[string]string{}, cookie, csrf)
	if dispatch.Code != http.StatusOK {
		t.Fatalf("dispatch status %d: %s", dispatch.Code, dispatch.Body.String())
	}
	created := decodeObject(t, dispatch)["dispatch"].(map[string]any)["created"].([]any)
	if len(created) != 1 {
		t.Fatalf("dispatch created = %v", created)
	}
	jobID := created[0].(map[string]any)["jobId"].(string)
	workerID, workerToken := queueWorker(t, app, cookie, csrf)
	claim := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/claim", workerToken, map[string]any{})
	if claim.Code != http.StatusOK {
		t.Fatalf("claim status %d: %s", claim.Code, claim.Body.String())
	}
	attemptID := decodeObject(t, claim)["attemptId"].(string)

	// Cancel through the attempt-scoped endpoint, then verify idempotent job cancel and 404s.
	if rec := adminCall(t, app, http.MethodPost, "/v1/attempts/"+attemptID+"/cancel", map[string]string{"reason": "attempt stop"}, cookie, csrf); rec.Code != http.StatusOK || decodeObject(t, rec)["executionState"] != "cancelled" {
		t.Fatalf("cancel attempt = %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/jobs/"+jobID+"/cancel", map[string]string{"reason": "again"}, cookie, csrf); rec.Code != http.StatusOK || decodeObject(t, rec)["executionState"] != "cancelled" {
		t.Fatalf("repeat cancel job = %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/jobs/missing-job/cancel", map[string]string{}, cookie, csrf); rec.Code != http.StatusNotFound {
		t.Fatalf("cancel missing job = %d", rec.Code)
	}
	if rec := adminCall(t, app, http.MethodPost, "/v1/attempts/missing-attempt/cancel", map[string]string{}, cookie, csrf); rec.Code != http.StatusNotFound {
		t.Fatalf("cancel missing attempt = %d", rec.Code)
	}

	// Window budget exhaustion reasons are surfaced after an attempt was started.
	again := adminCall(t, app, http.MethodPost, "/v1/projects/queue-policy/queue/dispatch", map[string]string{}, cookie, csrf)
	if again.Code != http.StatusOK {
		t.Fatalf("second dispatch status %d: %s", again.Code, again.Body.String())
	}
	second := decodeObject(t, again)["dispatch"].(map[string]any)
	if second["stopped"] != true || !strings.Contains(second["reason"].(string), "quota") {
		t.Fatalf("expected quota stop reason, got %s", again.Body.String())
	}
}

func TestPostgresContinuousSchedulingCancellationAndRetry(t *testing.T) {
	db, ctx := openAdminTestDB(t)
	cfg, _ := privateKeyConfig(t)
	cfg.ForgejoURL = "https://example.invalid"
	cfg.ForgejoAuthorization = "token fixture"
	cfg.ForgejoCommitName = "Fixture Service"
	cfg.ForgejoCommitEmail = "service@example.invalid"
	const r1 = "1111111111111111111111111111111111111111"
	fake := &fakeQueueSource{head: r1, revisions: map[string]map[string]string{}}
	addRevision(fake, r1, map[string]map[string]string{
		"01-task": changeFiles("01-task", "# Task\n", "- [ ] 1.1 Do work\n"),
	}, 2)
	app := newAPIWithQueueSource(db, cfg, fake)
	cookie, csrf := bootstrapAdmin(t, app, "admin", "admin-password-123")
	if rec := adminCall(t, app, http.MethodPost, "/v1/chatgpt/credential-key", map[string]string{"action": "generate"}, cookie, csrf); rec.Code != http.StatusCreated {
		t.Fatalf("credential key status %d: %s", rec.Code, rec.Body.String())
	}
	type scheduledAttempt struct {
		jobID, workerID, workerToken, attemptID string
		fencing                                 any
	}
	setupProject := func(projectID string) scheduledAttempt {
		if rec := adminCall(t, app, http.MethodPost, "/v1/projects", queueProjectBody(projectID, "https://example.invalid/fixture/"+projectID, r1), cookie, csrf); rec.Code != http.StatusCreated {
			t.Fatalf("create %s status %d: %s", projectID, rec.Code, rec.Body.String())
		}
		configureQueueModel(t, app, cookie, csrf, projectID, projectID+"-model", []string{"coding", "tool-use", "structured-output"})
		if rec := adminCall(t, app, http.MethodPost, "/v1/projects/"+projectID+"/scan", map[string]string{"revision": r1}, cookie, csrf); rec.Code != http.StatusOK {
			t.Fatalf("scan %s status %d: %s", projectID, rec.Code, rec.Body.String())
		}
		dispatch := adminCall(t, app, http.MethodPost, "/v1/projects/"+projectID+"/queue/dispatch", map[string]string{}, cookie, csrf)
		if dispatch.Code != http.StatusOK {
			t.Fatalf("dispatch %s status %d: %s", projectID, dispatch.Code, dispatch.Body.String())
		}
		created := decodeObject(t, dispatch)["dispatch"].(map[string]any)["created"].([]any)
		if len(created) != 1 {
			t.Fatalf("dispatch %s created = %v", projectID, created)
		}
		jobID := created[0].(map[string]any)["jobId"].(string)
		workerID, workerToken := queueWorker(t, app, cookie, csrf)
		claim := workerCall(t, app, http.MethodPost, "/v1/workers/"+workerID+"/claim", workerToken, map[string]any{})
		if claim.Code != http.StatusOK {
			t.Fatalf("claim %s status %d: %s", projectID, claim.Code, claim.Body.String())
		}
		claimBody := decodeObject(t, claim)
		return scheduledAttempt{jobID: jobID, workerID: workerID, workerToken: workerToken, attemptID: claimBody["attemptId"].(string), fencing: claimBody["fencingToken"]}
	}

	// --- Cancellation + stale fencing rejection ---
	cancel := setupProject("queue-cancel")
	cancelJob, cancelToken, cancelAttempt, cancelFencing := cancel.jobID, cancel.workerToken, cancel.attemptID, cancel.fencing
	cancelRec := adminCall(t, app, http.MethodPost, "/v1/jobs/"+cancelJob+"/cancel", map[string]string{"reason": "operator stop"}, cookie, csrf)
	if cancelRec.Code != http.StatusOK || decodeObject(t, cancelRec)["executionState"] != "cancelled" {
		t.Fatalf("cancel status %d: %s", cancelRec.Code, cancelRec.Body.String())
	}
	var attemptState, jobState, queueState, queueReason string
	if err := db.QueryRow(ctx, `SELECT state FROM attempts WHERE id=$1`, cancelAttempt).Scan(&attemptState); err != nil || attemptState != "cancelled" {
		t.Fatalf("attempt state after cancel = %s err=%v", attemptState, err)
	}
	if err := db.QueryRow(ctx, `SELECT execution_state FROM jobs WHERE id=$1`, cancelJob).Scan(&jobState); err != nil || jobState != "cancelled" {
		t.Fatalf("job state after cancel = %s err=%v", jobState, err)
	}
	if err := db.QueryRow(ctx, `SELECT state,reason FROM delivery_queue WHERE job_id=$1`, cancelJob).Scan(&queueState, &queueReason); err != nil || queueState != "stopped" || !strings.Contains(queueReason, "cancelled") {
		t.Fatalf("queue after cancel = %s/%s err=%v", queueState, queueReason, err)
	}
	var leaseCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM leases WHERE job_id=$1`, cancelJob).Scan(&leaseCount); err != nil || leaseCount != 0 {
		t.Fatalf("lease count after cancel = %d err=%v", leaseCount, err)
	}
	stale := workerCall(t, app, http.MethodPost, "/v1/attempts/"+cancelAttempt+"/complete", cancelToken, map[string]any{"fencingToken": cancelFencing, "exitStatus": 0, "result": map[string]any{"changedFiles": []string{}}})
	if stale.Code != http.StatusConflict || decodeObject(t, stale)["error"] != "stale_lease" {
		t.Fatalf("stale completion after cancel = %d %s", stale.Code, stale.Body.String())
	}
	if err := db.QueryRow(ctx, `SELECT state FROM attempts WHERE id=$1`, cancelAttempt).Scan(&attemptState); err != nil || attemptState != "cancelled" {
		t.Fatalf("stale completion overwrote attempt state = %s err=%v", attemptState, err)
	}
	heartbeat := workerCall(t, app, http.MethodPost, "/v1/attempts/"+cancelAttempt+"/heartbeat", cancelToken, map[string]any{"fencingToken": cancelFencing})
	if heartbeat.Code != http.StatusConflict {
		t.Fatalf("heartbeat after cancel = %d %s", heartbeat.Code, heartbeat.Body.String())
	}

	// --- Bounded transient retry then permanent escalation ---
	retry := setupProject("queue-retry")
	if rec := adminCall(t, app, http.MethodPut, "/v1/projects/queue-retry/scheduling", map[string]any{"maxRetries": 1, "retryBackoffSeconds": 0}, cookie, csrf); rec.Code != http.StatusOK {
		t.Fatalf("put retry policy status %d: %s", rec.Code, rec.Body.String())
	}
	retryJob, retryToken, retryAttempt, retryFencing, retryWorkerID := retry.jobID, retry.workerToken, retry.attemptID, retry.fencing, retry.workerID
	retryComplete := workerCall(t, app, http.MethodPost, "/v1/attempts/"+retryAttempt+"/complete", retryToken, map[string]any{"fencingToken": retryFencing, "exitStatus": 1, "result": map[string]any{"retryable": true, "changedFiles": []string{}}})
	if retryComplete.Code != http.StatusOK || decodeObject(t, retryComplete)["executionState"] != "ready" || decodeObject(t, retryComplete)["retryScheduled"] != true {
		t.Fatalf("first transient completion = %d %s", retryComplete.Code, retryComplete.Body.String())
	}
	var retryJobState string
	var attemptCount int
	if err := db.QueryRow(ctx, `SELECT execution_state,attempt_count FROM jobs WHERE id=$1`, retryJob).Scan(&retryJobState, &attemptCount); err != nil || retryJobState != "ready" || attemptCount != 1 {
		t.Fatalf("job after transient retry = %s/%d err=%v", retryJobState, attemptCount, err)
	}
	var retryBlockers int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM project_blockers WHERE project_id='queue-retry' AND status='open'`).Scan(&retryBlockers); err != nil || retryBlockers != 0 {
		t.Fatalf("transient retry created blockers: %d err=%v", retryBlockers, err)
	}
	// Claim the retried job again and fail transiently past the retry limit.
	retryClaim2 := workerCall(t, app, http.MethodPost, "/v1/workers/"+retryWorkerID+"/claim", retryToken, map[string]any{})
	if retryClaim2.Code != http.StatusOK || decodeObject(t, retryClaim2)["jobId"] != retryJob {
		t.Fatalf("second claim status %d: %s", retryClaim2.Code, retryClaim2.Body.String())
	}
	claim2Body := decodeObject(t, retryClaim2)
	secondAttempt := claim2Body["attemptId"].(string)
	secondFencing := claim2Body["fencingToken"]
	exhausted := workerCall(t, app, http.MethodPost, "/v1/attempts/"+secondAttempt+"/complete", retryToken, map[string]any{"fencingToken": secondFencing, "exitStatus": 1, "result": map[string]any{"retryable": true, "changedFiles": []string{}}})
	if exhausted.Code != http.StatusOK || decodeObject(t, exhausted)["executionState"] != "failed" || decodeObject(t, exhausted)["permanentFailure"] != true {
		t.Fatalf("exhausted retry completion = %d %s", exhausted.Code, exhausted.Body.String())
	}
	var blockerKind string
	if err := db.QueryRow(ctx, `SELECT kind FROM project_blockers WHERE project_id='queue-retry' AND status='open'`).Scan(&blockerKind); err != nil || blockerKind != "permanent-failure" {
		t.Fatalf("retry escalation blocker = %s err=%v", blockerKind, err)
	}
	noJob := workerCall(t, app, http.MethodPost, "/v1/workers/"+retryWorkerID+"/claim", retryToken, map[string]any{})
	if noJob.Code != http.StatusNoContent {
		t.Fatalf("claim after escalation = %d %s (expected no retry loop)", noJob.Code, noJob.Body.String())
	}
}


