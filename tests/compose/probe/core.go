package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	composeSecretInitial = "compose-secret-value-initial-not-for-logs"
	composeSecretRotated = "compose-secret-value-rotated-not-for-logs"
	composeTempSecret    = "compose-temp-secret-value-not-for-logs"
)

func stringValue(value map[string]any, key string) string {
	text, _ := value[key].(string)
	return text
}

func mapValue(value map[string]any, key string) map[string]any {
	item, _ := value[key].(map[string]any)
	return item
}

func listValue(value map[string]any, key string) []any {
	items, _ := value[key].([]any)
	return items
}

func runCoreProbe() error {
	seed, err := readSeed()
	if err != nil {
		return err
	}
	base := controlPlaneURL()
	fmt.Println("probe: checking service health and admin bootstrap")
	if status, body, err := newSessionClient(base).do(http.MethodGet, "/readyz", nil, nil); err != nil || status != http.StatusOK {
		return fmt.Errorf("readyz: %d %v %.200s", status, err, body)
	}
	probeClient := newSessionClient(base)
	if status, body, err := probeClient.do(http.MethodGet, "/v1/projects", nil, nil); err != nil || status != http.StatusUnauthorized {
		return fmt.Errorf("unauthenticated admin read should be 401: %d %v %.200s", status, err, body)
	}
	healthStatus, healthBody, err := probeClient.do(http.MethodGet, "/healthz", nil, nil)
	if err != nil || healthStatus != http.StatusOK || !strings.Contains(string(healthBody), `"alive"`) {
		return fmt.Errorf("healthz: %d %v %.200s", healthStatus, err, healthBody)
	}
	admin, err := adminSession(base)
	if err != nil {
		return err
	}
	signInClient := newSessionClient(base)
	if status, body, err := signInClient.do(http.MethodPost, "/v1/admin/sign-in", map[string]string{"username": "admin", "password": "compose-admin-password-123"}, nil); err != nil || status != http.StatusOK {
		return fmt.Errorf("admin sign-in: %d %v %.300s", status, err, body)
	}
	noCSRF := *admin
	noCSRF.csrf = ""
	if status, body, _ := noCSRF.do(http.MethodPost, "/v1/providers", map[string]any{"id": "csrf-probe", "baseUrl": "https://api.example.invalid", "apiKey": "csrf-probe-key", "enabled": true}, nil); status != http.StatusForbidden || !strings.Contains(string(body), "csrf_required") {
		return fmt.Errorf("missing csrf should be rejected: %d %.300s", status, body)
	}
	if status, body, err := admin.do(http.MethodGet, "/v1/setup-status", nil, nil); err != nil || status != http.StatusOK || !strings.Contains(string(body), `"status":"complete"`) {
		return fmt.Errorf("setup status: %d %v %.300s", status, err, body)
	}
	for _, path := range []string{"/console", "/assets/console.js"} {
		status, body, err := admin.do(http.MethodGet, path, nil, nil)
		if err != nil || status != http.StatusOK || strings.Contains(string(body), composeSecretInitial) {
			return fmt.Errorf("console asset %s: %d %v", path, status, err)
		}
	}
	consoleCode, consoleBody, err := admin.do(http.MethodGet, "/console", nil, nil)
	if err != nil || consoleCode != http.StatusOK || !strings.Contains(string(consoleBody), "Change delivery queue") {
		return fmt.Errorf("console missing queue panel: %d %v", consoleCode, err)
	}
	keyCode, keyBody, err := admin.do(http.MethodGet, "/v1/chatgpt/credential-key", nil, nil)
	if err != nil || keyCode != http.StatusOK || !strings.Contains(string(keyBody), `"configured":true`) {
		return fmt.Errorf("credential key not configured: %d %v %.200s", keyCode, err, keyBody)
	}

	fmt.Println("probe: configuring providers, models and project")
	status, body, err := admin.do(http.MethodPost, "/v1/providers", map[string]any{
		"id": "compose-provider", "baseUrl": mockProviderURL(), "apiKey": "compose-provider-key", "enabled": true,
	}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("create provider: %d %v %.300s", status, err, body)
	}
	status, body, err = admin.do(http.MethodPost, "/v1/models", map[string]any{
		"id": "compose-model", "providerId": "compose-provider", "modelSlug": "probe-model", "enabled": true,
		"capabilities": []string{"coding", "tool-use", "structured-output"},
	}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("create model: %d %v %.300s", status, err, body)
	}
	status, body, err = admin.do(http.MethodPost, "/v1/models", map[string]any{
		"id": "compose-weak-model", "providerId": "compose-provider", "modelSlug": "probe-weak-model", "enabled": true,
		"capabilities": []string{"tool-use"},
	}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("create weak model: %d %v %.300s", status, err, body)
	}
	roleYAML, err := fixtureFile(".agents/roles/developer.yaml")
	if err != nil {
		return err
	}
	policyYAML, err := fixtureFile(".agent-platform/agents.yml")
	if err != nil {
		return err
	}
	registerProject := func(projectID, repositoryURL, revision, modelID string) error {
		status, body, err := admin.do(http.MethodPost, "/v1/projects", map[string]any{
			"id": projectID, "repositoryUrl": repositoryURL, "credentialRef": "none",
			"stableBranch": "main", "sourceRevision": revision,
			"roles": map[string]any{"developer": roleYAML}, "agentPolicy": policyYAML,
		}, nil)
		if err != nil || status != http.StatusCreated {
			return fmt.Errorf("create project %s: %d %v %.300s", projectID, status, err, body)
		}
		status, body, err = admin.do(http.MethodPut, "/v1/projects/"+projectID+"/models/development", map[string]string{"modelId": modelID}, nil)
		if err != nil || status != http.StatusOK {
			return fmt.Errorf("map model %s: %d %v %.300s", projectID, status, err, body)
		}
		return nil
	}
	if err := registerProject(seed.ProjectID, seed.RepositoryURL, seed.Revision, "compose-model"); err != nil {
		return err
	}
	if err := registerProject("compose-incompatible", seed.RepositoryURL, seed.Revision, "compose-weak-model"); err != nil {
		return err
	}
	if err := registerProject("compose-gate", seed.GateRepositoryURL, seed.GateRevision, "compose-model"); err != nil {
		return err
	}

	fmt.Println("probe: exercising secret lifecycle and metadata redaction")
	status, body, err = admin.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/secrets", map[string]any{"name": "compose-secret", "value": composeSecretInitial}, nil)
	if err != nil || status != http.StatusCreated || strings.Contains(string(body), composeSecretInitial) {
		return fmt.Errorf("create secret: %d %v %.300s", status, err, body)
	}
	status, body, err = admin.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/secrets/compose-secret/rotate", map[string]any{"value": composeSecretRotated}, nil)
	if err != nil || status != http.StatusOK || strings.Contains(string(body), composeSecretRotated) {
		return fmt.Errorf("rotate secret: %d %v %.300s", status, err, body)
	}
	status, body, err = admin.do(http.MethodGet, "/v1/projects/"+seed.ProjectID+"/secrets/compose-secret", nil, nil)
	if err != nil || status != http.StatusOK || strings.Contains(string(body), composeSecretRotated) || strings.Contains(string(body), composeSecretInitial) || !strings.Contains(string(body), `"backend":"local"`) || !strings.Contains(string(body), `"latestVersion":2`) {
		return fmt.Errorf("secret detail: %d %v %.300s", status, err, body)
	}
	status, body, err = admin.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/secrets", map[string]any{"name": "compose-temp-secret", "value": composeTempSecret}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("create temp secret: %d %v %.300s", status, err, body)
	}
	status, body, err = admin.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/secrets/compose-temp-secret/revoke", map[string]any{}, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("revoke temp secret: %d %v %.300s", status, err, body)
	}
	status, body, err = admin.do(http.MethodGet, "/v1/projects/"+seed.ProjectID+"/secrets/compose-temp-secret", nil, nil)
	if err != nil || status != http.StatusOK || !strings.Contains(string(body), `"state":"disabled"`) {
		return fmt.Errorf("revoked secret detail: %d %v %.300s", status, err, body)
	}
	if status, body, err := admin.do(http.MethodPost, "/v1/projects/compose-gate/secrets", map[string]any{"name": "compose-secret", "value": composeSecretRotated}, nil); err != nil || status != http.StatusCreated || strings.Contains(string(body), composeSecretRotated) {
		return fmt.Errorf("create gate secret: %d %v %.300s", status, err, body)
	}

	fmt.Println("probe: creating and activating probe worker")
	status, body, err = admin.do(http.MethodPost, "/v1/workers", map[string]string{}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("create worker: %d %v %.300s", status, err, body)
	}
	workerValue, err := decodeMap(body)
	if err != nil {
		return err
	}
	workerID := stringValue(workerValue, "id")
	workerToken := stringValue(workerValue, "workerToken")
	if workerID == "" || len(workerToken) != 64 {
		return fmt.Errorf("unexpected worker response")
	}
	if err := writeStateJSON("worker.json", workerState{ID: workerID, Token: workerToken, ControlPlaneURL: base}); err != nil {
		return err
	}
	workerClient := newTokenClient(base, workerToken)
	if err := waitUntil(60*time.Second, 200*time.Millisecond, func() (bool, error) {
		status, body, err := admin.do(http.MethodGet, "/v1/workers/"+workerID, nil, nil)
		if err != nil || status != http.StatusOK {
			return false, fmt.Errorf("worker read: %d %v", status, err)
		}
		return strings.Contains(string(body), `"runtime":"opencode"`), nil
	}); err != nil {
		return fmt.Errorf("worker registration: %w", err)
	}
	status, body, err = admin.do(http.MethodPost, "/v1/workers/"+workerID+"/active", map[string]string{}, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("activate worker: %d %v %.300s", status, err, body)
	}
	// Negative worker identity checks.
	if status, _, _ := newTokenClient(base, strings.Repeat("0", 64)).do(http.MethodPost, "/v1/workers/"+workerID+"/claim", map[string]any{}, nil); status != http.StatusUnauthorized {
		return fmt.Errorf("wrong worker token claim status %d", status)
	}
	if status, _, _ := workerClient.do(http.MethodGet, "/v1/workers/22222222-2222-4222-8222-222222222222/state", nil, nil); status != http.StatusForbidden {
		return fmt.Errorf("cross-worker state status %d", status)
	}
	if status, _, _ := workerClient.do(http.MethodPost, "/v1/attempts/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/heartbeat", map[string]any{"fencingToken": 1}, nil); status != http.StatusConflict {
		return fmt.Errorf("stale heartbeat status %d", status)
	}
	if status, body, err := workerClient.do(http.MethodGet, "/v1/git/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/fixture/gate.git/info/refs?service=git-upload-pack", nil, map[string]string{"Authorization": "Bearer " + strings.Repeat("0", 64), "X-Agent-Worker": workerToken}); err != nil || status != http.StatusForbidden {
		return fmt.Errorf("invalid git grant should be 403: %d %v %.300s", status, err, body)
	}

	fmt.Println("probe: running manual worker gate, publication, review and merge")
	manualTask := map[string]any{"id": "probe-gate", "revision": 1, "projectId": "compose-gate", "scope": "Create probe-result.txt for gate probe", "workloadKind": "development"}
	status, body, err = admin.do(http.MethodPost, "/v1/projects/compose-gate/tasks", map[string]any{
		"id": "probe-gate", "revision": 1, "sourceCommit": seed.GateRevision, "bootstrap": true, "definition": manualTask,
	}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("create manual task: %d %v %.300s", status, err, body)
	}
	taskValue, _ := decodeMap(body)
	job1 := stringValue(taskValue, "jobId")
	result1, err := waitForProbeResult(job1)
	if err != nil {
		return err
	}
	if err := waitJobImplemented(admin, job1); err != nil {
		return err
	}
	if status, body, err := workerClient.do(http.MethodPost, "/v1/attempts/"+result1.AttemptID+"/complete", map[string]any{"fencingToken": 1, "exitStatus": 0, "result": map[string]any{"changedFiles": []string{}}}, nil); err != nil || status != http.StatusConflict {
		return fmt.Errorf("stale completion fencing status %d: %v %.300s", status, err, body)
	}
	if !result1.SecretRedeemed || result1.SecretHash != sha256Hex(composeSecretRotated) || !result1.GrantReplayDenied {
		return fmt.Errorf("secret grant/redeem boundary failed: %+v", result1)
	}
	var approvalRows []map[string]any
	if status, body, err = admin.do(http.MethodGet, "/v1/approvals?jobId="+job1, nil, nil); err != nil || status != http.StatusOK || json.Unmarshal(body, &approvalRows) != nil || len(approvalRows) != 0 {
		return fmt.Errorf("unexpected initial approvals: %d %v %s", status, err, body)
	}
	pr1, err := publishProbeJob(admin, job1, result1.HeadCommit, "Compose gate probe")
	if err != nil {
		return err
	}
	if err := runHumanGate(admin, workerClient, seed, "fixture/gate", job1, result1.HeadCommit, pr1, true); err != nil {
		return err
	}
	if err := mergeProbeJobAndRequire(admin, job1, true); err != nil {
		return err
	}
	if status, body, err := admin.do(http.MethodGet, "/v1/jobs/"+job1, nil, nil); err != nil || status != http.StatusOK || !strings.Contains(string(body), `"integrationState":"merged"`) {
		return fmt.Errorf("job not merged: %d %v %.300s", status, err, body)
	}
	// Verify seeded content was actually merged on the stable branch.
	contentsStatus, contentsBody, err := newForgejoBasic(forgejoURL(), seed.AdminUser, seed.AdminPassword).do(http.MethodGet, "/repos/fixture/gate/contents/probe-result.txt?ref=main", nil)
	if err != nil || contentsStatus != http.StatusOK {
		return fmt.Errorf("merged file not visible: %d %v %.300s", contentsStatus, err, contentsBody)
	}
	contentValue, _ := decodeMap(contentsBody)
	decoded, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(stringValue(contentValue, "content"), "\n", ""))
	if !strings.Contains(string(decoded), "job="+job1) {
		return fmt.Errorf("merged content mismatch: %q", decoded)
	}

	fmt.Println("probe: scanning stable branch, readiness, blockers and queue dispatch")
	status, body, err = admin.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/scan", map[string]any{}, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("scan: %d %v %.300s", status, err, body)
	}
	scanValue, err := decodeMap(body)
	if err != nil {
		return err
	}
	scanSummary := mapValue(scanValue, "scan")
	if stringValue(scanSummary, "status") != "complete" {
		return fmt.Errorf("scan status: %s", scanSummary["status"])
	}
	scanRevision := stringValue(scanSummary, "sourceRevision")
	board := mapValue(scanValue, "queue")
	changes := listValue(board, "changes")
	if len(changes) != 6 {
		return fmt.Errorf("expected 6 active fixture changes, got %d", len(changes))
	}
	for _, raw := range changes {
		if changeID := stringValue(raw.(map[string]any), "changeId"); changeID == "00-base" || strings.Contains(changeID, "archive") {
			return fmt.Errorf("archived change leaked into scan")
		}
	}
	status, body, err = admin.do(http.MethodGet, "/v1/projects/"+seed.ProjectID+"/blockers?status=open", nil, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("list blockers: %d %v %.300s", status, err, body)
	}
	var blockers []map[string]any
	if err := json.Unmarshal(body, &blockers); err != nil {
		return err
	}
	findBlocker := func(changeID, kind string) map[string]any {
		for _, blocker := range blockers {
			if stringValue(blocker, "changeId") == changeID && stringValue(blocker, "kind") == kind {
				return blocker
			}
		}
		return nil
	}
	for _, want := range [][2]string{{"03-missing-plan", "missing-artifact"}, {"03-missing-plan", "plan-unapproved"}, {"04-blocked-dep", "dependency-not-delivered"}, {"05-question", "unresolved-question"}, {"06-protected", "policy-denied"}} {
		if findBlocker(want[0], want[1]) == nil {
			return fmt.Errorf("missing blocker %s/%s", want[0], want[1])
		}
	}
	questionBlocker := findBlocker("05-question", "unresolved-question")
	status, body, err = admin.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/blockers/"+stringValue(questionBlocker, "id")+"/resolve", map[string]string{"resolution": "resolved by compose human probe"}, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("resolve blocker: %d %v %.300s", status, err, body)
	}
	status, body, err = admin.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/scan", map[string]any{"revision": scanRevision}, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("rescan after resolution: %d %v %.300s", status, err, body)
	}
	if err := waitUntil(10*time.Second, 200*time.Millisecond, func() (bool, error) {
		status, body, err := admin.do(http.MethodGet, "/v1/projects/"+seed.ProjectID+"/queue", nil, nil)
		if err != nil || status != http.StatusOK {
			return false, fmt.Errorf("queue read: %d %v", status, err)
		}
		if strings.Contains(string(body), composeSecretRotated) || strings.Contains(string(body), composeSecretInitial) {
			return false, fmt.Errorf("queue leaked secret value")
		}
		queueValue, err := decodeMap(body)
		if err != nil {
			return false, err
		}
		for _, raw := range listValue(queueValue, "changes") {
			change := raw.(map[string]any)
			if stringValue(change, "changeId") == "05-question" {
				for _, rawItem := range listValue(change, "queueItems") {
					if stringValue(rawItem.(map[string]any), "state") == "waiting" {
						return true, nil
					}
				}
			}
		}
		return false, nil
	}); err != nil {
		return fmt.Errorf("question change not unblocked: %w", err)
	}
	status, body, err = admin.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/queue/dispatch", map[string]any{}, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("dispatch queue: %d %v %.300s", status, err, body)
	}
	dispatchValue, _ := decodeMap(body)
	dispatchMap := mapValue(dispatchValue, "dispatch")
	created := listValue(dispatchMap, "created")
	if len(created) != 1 || stringValue(created[0].(map[string]any), "changeId") != "01-probe" {
		return fmt.Errorf("unexpected queue dispatch: %.300s", body)
	}
	job2 := stringValue(created[0].(map[string]any), "jobId")
	result2, err := waitForProbeResult(job2)
	if err != nil {
		return err
	}
	if err := waitJobImplemented(admin, job2); err != nil {
		return err
	}
	if !result2.SecretRedeemed || result2.SecretHash != sha256Hex(composeSecretRotated) {
		return fmt.Errorf("queue worker secret boundary failed: %+v", result2)
	}
	pr2, err := publishProbeJob(admin, job2, result2.HeadCommit, "Compose queue probe")
	if err != nil {
		return err
	}
	if err := runHumanGate(admin, workerClient, seed, "fixture/managed", job2, result2.HeadCommit, pr2, true); err != nil {
		return err
	}
	fmt.Println("probe: merging queue change and verifying continuation")
	mergeBody, err := mergeProbeJob(admin, job2)
	if err != nil {
		return err
	}
	if mergeBody["merged"] != true {
		return fmt.Errorf("queue merge did not merge: %.300s", mergeBody)
	}
	continuation := mapValue(mergeBody, "continuation")
	continuationDispatch := mapValue(continuation, "dispatch")
	nextCreated := listValue(continuationDispatch, "created")
	if len(nextCreated) != 1 || stringValue(nextCreated[0].(map[string]any), "changeId") != "02-next" {
		return fmt.Errorf("unexpected continuation dispatch: %.300s", mergeBody)
	}
	job3 := stringValue(nextCreated[0].(map[string]any), "jobId")
	// Duplicate reconcile must not create a second next job.
	if status, body, err := admin.do(http.MethodPost, "/v1/jobs/"+job2+"/reconcile", map[string]any{}, nil); err != nil || status != http.StatusOK {
		return fmt.Errorf("duplicate reconcile: %d %v %.300s", status, err, body)
	} else {
		value, err := decodeMap(body)
		if err != nil {
			return err
		}
		if cont := mapValue(value, "continuation"); cont != nil {
			if created := listValue(mapValue(cont, "dispatch"), "created"); len(created) != 0 {
				return fmt.Errorf("duplicate reconcile created another job: %.300s", body)
			}
		}
		if stringValue(value, "integrationState") != "merged" {
			return fmt.Errorf("duplicate reconcile state: %.300s", body)
		}
	}
	_ = job3

	fmt.Println("probe: moved head and branch protection negative gates")
	latestRevision, err := forgejoBranchHead(seed, "fixture/managed", "main")
	if err != nil {
		return err
	}
	status, body, err = admin.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/tasks", map[string]any{
		"id": "probe-moved", "revision": 1, "sourceCommit": latestRevision, "bootstrap": true,
		"definition": map[string]any{"id": "probe-moved", "revision": 1, "projectId": seed.ProjectID, "scope": "Create probe-result.txt for moved head probe", "workloadKind": "development"},
	}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("create moved task: %d %v %.300s", status, err, body)
	}
	movedTaskValue, _ := decodeMap(body)
	jobMoved := stringValue(movedTaskValue, "jobId")
	movedResult, err := waitForProbeResult(jobMoved)
	if err != nil {
		return err
	}
	if err := waitJobImplemented(admin, jobMoved); err != nil {
		return err
	}
	prMoved, err := publishProbeJob(admin, jobMoved, movedResult.HeadCommit, "Compose moved head probe")
	if err != nil {
		return err
	}
	if err := markPRReady(seed, "fixture/managed", prMoved); err != nil {
		return err
	}
	if err := postForgejoStatus(seed, "fixture/managed", movedResult.HeadCommit, "success"); err != nil {
		return err
	}
	if err := postForgejoReview(seed, "fixture/managed", prMoved, "compose probe approval"); err != nil {
		return err
	}
	if err := createHumanApproval(admin, jobMoved, movedResult.HeadCommit); err != nil {
		return err
	}
	if status, body, err := admin.do(http.MethodPost, "/v1/jobs/"+jobMoved+"/reconcile", map[string]any{}, nil); err != nil || status != http.StatusOK || !strings.Contains(string(body), `"integrationState":"approved"`) {
		return fmt.Errorf("moved job approval: %d %v %.300s", status, err, body)
	}
	if err := createForgejoFile(seed, "fixture/managed", "ap-"+jobMoved, "probe-moved.txt", "moved head\n"); err != nil {
		return err
	}
	status, body, err = admin.do(http.MethodPost, "/v1/jobs/"+jobMoved+"/reconcile", map[string]any{}, nil)
	if err != nil || status != http.StatusOK || !strings.Contains(string(body), `"integrationState":"reconciling"`) {
		return fmt.Errorf("moved head did not reconcile: %d %v %.300s", status, err, body)
	}
	if status, body, err := admin.do(http.MethodPost, "/v1/jobs/"+jobMoved+"/merge", map[string]string{}, nil); err != nil || status != http.StatusConflict {
		return fmt.Errorf("moved head merge should be 409: %d %v %.300s", status, err, body)
	}
	// Branch protection toggle negative check on the first published job is covered by the gate helper.

	fmt.Println("probe: project bot scoped brokerage")
	status, body, err = admin.do(http.MethodPost, "/v1/bots", map[string]any{
		"id": "compose-bot", "projectId": seed.ProjectID, "forgejoUser": seed.BotUser,
		"forgejoToken":  seed.BotForgejoToken,
		"scopes":        []string{"request:create", "branch:push", "comment:write", "review:read"},
		"branchPattern": "bot/*",
	}, nil)
	if err != nil || status != http.StatusCreated || strings.Contains(string(body), seed.BotForgejoToken) {
		return fmt.Errorf("create bot: %d %v %.300s", status, err, body)
	}
	botValue, _ := decodeMap(body)
	botKey := stringValue(botValue, "apiKey")
	if len(botKey) != 64 {
		return fmt.Errorf("bot key missing")
	}
	botClient := newTokenClient(base, botKey)
	if status, _, _ := botClient.do(http.MethodGet, "/v1/projects", nil, nil); status != http.StatusUnauthorized {
		return fmt.Errorf("bot accessed admin route: %d", status)
	}
	if status, _, _ := botClient.do(http.MethodPost, "/v1/projects/other/bot/requests", map[string]any{"branch": "bot/probe"}, nil); status != http.StatusForbidden {
		return fmt.Errorf("bot crossed project boundary: %d", status)
	}
	if status, _, _ := botClient.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/bot/push-grants", map[string]any{"branch": "main"}, nil); status != http.StatusForbidden {
		return fmt.Errorf("bot got stable branch grant: %d", status)
	}
	if status, _, _ := botClient.do(http.MethodPost, "/v1/approvals", map[string]any{"jobId": job1, "reviewedCommit": result1.HeadCommit, "actorRef": "bot", "source": "api-human", "evidence": map[string]any{}}, nil); status != http.StatusUnauthorized {
		return fmt.Errorf("bot approval status %d", status)
	}
	if err := exerciseBotPushRequest(admin, botClient, seed); err != nil {
		return err
	}

	fmt.Println("probe: duplicate webhook delivery")
	webhookBody := []byte(fmt.Sprintf(`{"ref":"refs/heads/main","after":"%s"}`, latestRevision))
	mac := hmac.New(sha256.New, []byte(seed.WebhookSecret))
	_, _ = mac.Write(webhookBody)
	signature := hex.EncodeToString(mac.Sum(nil))
	postWebhook := func() (int, []byte, error) {
		request, _ := http.NewRequest(http.MethodPost, base+"/v1/events/forgejo", strings.NewReader(string(webhookBody)))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Forgejo-Delivery", "compose-delivery-1")
		request.Header.Set("X-Forgejo-Signature", signature)
		response, err := (&http.Client{Timeout: 20 * time.Second}).Do(request)
		if err != nil {
			return 0, nil, err
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		return response.StatusCode, data, nil
	}
	if status, body, err := postWebhook(); err != nil || status != http.StatusCreated || !strings.Contains(string(body), "recorded") {
		return fmt.Errorf("first webhook: %d %v %.300s", status, err, body)
	}
	if status, body, err := postWebhook(); err != nil || status != http.StatusOK || !strings.Contains(string(body), "duplicate") {
		return fmt.Errorf("duplicate webhook: %d %v %.300s", status, err, body)
	}

	fmt.Println("probe: incompatible model blocker")
	status, body, err = admin.do(http.MethodPost, "/v1/projects/compose-incompatible/scan", map[string]any{"revision": seed.Revision}, nil)
	if err != nil || status != http.StatusOK || !strings.Contains(string(body), "capability-unavailable") {
		return fmt.Errorf("incompatible model scan: %d %v %.300s", status, err, body)
	}
	fmt.Println("probe: core compose integration probes passed")
	return nil
}

func waitJobImplemented(admin *apiClient, jobID string) error {
	return waitUntil(30*time.Second, 150*time.Millisecond, func() (bool, error) {
		status, body, err := admin.do(http.MethodGet, "/v1/jobs/"+jobID, nil, nil)
		if err != nil || status != http.StatusOK {
			return false, fmt.Errorf("job read: %d %v", status, err)
		}
		value, err := decodeMap(body)
		if err != nil {
			return false, err
		}
		if value["executionState"] == "failed" {
			return false, fmt.Errorf("job %s failed: %.300s", jobID, body)
		}
		return value["executionState"] == "implemented", nil
	})
}

func waitForProbeResult(jobID string) (probeJobResult, error) {
	var result probeJobResult
	path := filepath.Join(stateDir(), "results", jobID+".json")
	errPath := filepath.Join(stateDir(), "results", jobID+".error")
	if err := waitUntil(120*time.Second, 250*time.Millisecond, func() (bool, error) {
		if data, err := os.ReadFile(errPath); err == nil {
			return false, fmt.Errorf("probe worker error: %s", data)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return false, nil
		}
		return true, json.Unmarshal(data, &result)
	}); err != nil {
		return result, fmt.Errorf("waiting for probe result %s: %w", jobID, err)
	}
	return result, nil
}

func publishProbeJob(admin *apiClient, jobID, headCommit, title string) (int64, error) {
	status, body, err := admin.do(http.MethodPost, "/v1/jobs/"+jobID+"/publish", map[string]any{
		"branch": "ap-" + jobID, "headCommit": headCommit, "title": title,
	}, nil)
	if err != nil || (status != http.StatusCreated && status != http.StatusOK) {
		return 0, fmt.Errorf("publish %s: %d %v %.300s", jobID, status, err, body)
	}
	value, err := decodeMap(body)
	if err != nil {
		return 0, err
	}
	number, ok := value["pullRequestNumber"].(float64)
	if !ok || number < 1 {
		return 0, fmt.Errorf("publish response missing PR number: %.300s", body)
	}
	return int64(number), nil
}

func createHumanApproval(admin *apiClient, jobID, head string) error {
	status, body, err := admin.do(http.MethodPost, "/v1/approvals", map[string]any{
		"jobId": jobID, "reviewedCommit": head, "actorRef": "human-reviewer", "source": "api-human",
		"evidence": map[string]any{"probe": "compose-test"},
	}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("human approval: %d %v %.300s", status, err, body)
	}
	return nil
}

func postForgejoStatus(seed seedState, repo, head, state string) error {
	client := newForgejoBasic(seed.ForgejoURL, seed.AdminUser, seed.AdminPassword)
	status, body, err := client.do(http.MethodPost, "/repos/"+repo+"/statuses/"+head, map[string]any{
		"context": "ci/test", "description": "compose probe independent CI", "state": state,
	})
	if err != nil || (status != http.StatusCreated && status != http.StatusOK) {
		return fmt.Errorf("post status %s: %d %v %.300s", state, status, err, body)
	}
	return nil
}

func postForgejoReview(seed seedState, repo string, prNumber int64, bodyText string) error {
	client := newForgejoBasic(seed.ForgejoURL, seed.ReviewerUser, seed.ReviewerPassword)
	status, body, err := client.do(http.MethodPost, fmt.Sprintf("/repos/%s/pulls/%d/reviews", repo, prNumber), map[string]any{
		"body": bodyText, "event": "APPROVED",
	})
	if err != nil || (status != http.StatusOK && status != http.StatusCreated) {
		return fmt.Errorf("post review: %d %v %.300s", status, err, body)
	}
	return nil
}

func markPRReady(seed seedState, repo string, prNumber int64) error {
	client := newForgejoBasic(seed.ForgejoURL, seed.AdminUser, seed.AdminPassword)
	status, body, err := client.do(http.MethodPatch, fmt.Sprintf("/repos/%s/pulls/%d", repo, prNumber), map[string]any{"title": "Compose probe ready PR"})
	if err != nil || (status != http.StatusOK && status != http.StatusCreated) {
		return fmt.Errorf("mark PR ready: %d %v %.300s", status, err, body)
	}
	return nil
}

func runHumanGate(admin *apiClient, workerClient *apiClient, seed seedState, repo, jobID, head string, prNumber int64, checkFailedCI bool) error {
	if err := markPRReady(seed, repo, prNumber); err != nil {
		return err
	}
	if status, body, err := admin.do(http.MethodPost, "/v1/jobs/"+jobID+"/merge", map[string]string{}, nil); err != nil || status != http.StatusConflict || !strings.Contains(string(body), "integration_not_approved") {
		return fmt.Errorf("merge before approval: %d %v %.300s", status, err, body)
	}
	if status, _, _ := workerClient.do(http.MethodPost, "/v1/approvals", map[string]any{
		"jobId": jobID, "reviewedCommit": head, "actorRef": "probe-worker", "source": "api-human", "evidence": map[string]any{},
	}, nil); status != http.StatusUnauthorized {
		return fmt.Errorf("worker self-approval status %d", status)
	}
	if checkFailedCI {
		if err := postForgejoStatus(seed, repo, head, "failure"); err != nil {
			return err
		}
		status, body, err := admin.do(http.MethodPost, "/v1/jobs/"+jobID+"/reconcile", map[string]any{}, nil)
		if err != nil || status != http.StatusOK || strings.Contains(string(body), `"integrationState":"approved"`) || strings.Contains(string(body), `"merged":true`) {
			return fmt.Errorf("failed CI gate: %d %v %.300s", status, err, body)
		}
	}
	if err := postForgejoStatus(seed, repo, head, "success"); err != nil {
		return err
	}
	if err := postForgejoReview(seed, repo, prNumber, "compose probe approval"); err != nil {
		return err
	}
	if err := createHumanApproval(admin, jobID, head); err != nil {
		return err
	}
	status, body, err := admin.do(http.MethodPost, "/v1/jobs/"+jobID+"/reconcile", map[string]any{}, nil)
	if err != nil || status != http.StatusOK || !strings.Contains(string(body), `"integrationState":"approved"`) {
		return fmt.Errorf("approved reconcile: %d %v %.300s", status, err, body)
	}
	// Branch-protection negative check: temporarily weaken protection and require rejection.
	originalProtection, err := getProtection(seed, repo)
	if err != nil {
		return err
	}
	weakened := cloneMap(originalProtection)
	weakened["required_approvals"] = 0
	if err := patchProtection(seed, repo, weakened); err != nil {
		return err
	}
	status, body, err = admin.do(http.MethodPost, "/v1/jobs/"+jobID+"/merge", map[string]string{}, nil)
	if err != nil || status != http.StatusConflict || !strings.Contains(string(body), "forgejo_protection_unverified") {
		_ = patchProtection(seed, repo, originalProtection)
		return fmt.Errorf("unprotected merge status %d: %v %.300s", status, err, body)
	}
	if err := patchProtection(seed, repo, originalProtection); err != nil {
		return err
	}
	return nil
}

func mergeProbeJob(admin *apiClient, jobID string) (map[string]any, error) {
	status, body, err := admin.do(http.MethodPost, "/v1/jobs/"+jobID+"/merge", map[string]string{}, nil)
	if err != nil || status != http.StatusOK {
		return nil, fmt.Errorf("merge %s: %d %v %.300s", jobID, status, err, body)
	}
	return decodeMap(body)
}

func mergeProbeJobAndRequire(admin *apiClient, jobID string, merged bool) error {
	value, err := mergeProbeJob(admin, jobID)
	if err != nil {
		return err
	}
	if value["merged"] != merged {
		return fmt.Errorf("merge result for %s: %v", jobID, value["merged"])
	}
	return nil
}

func getProtection(seed seedState, repo string) (map[string]any, error) {
	client := newForgejoBasic(seed.ForgejoURL, seed.AdminUser, seed.AdminPassword)
	status, body, err := client.do(http.MethodGet, "/repos/"+repo+"/branch_protections/main", nil)
	if err != nil || status != http.StatusOK {
		return nil, fmt.Errorf("get protection: %d %v %.300s", status, err, body)
	}
	return decodeMap(body)
}

func patchProtection(seed seedState, repo string, protection map[string]any) error {
	client := newForgejoBasic(seed.ForgejoURL, seed.AdminUser, seed.AdminPassword)
	status, body, err := client.do(http.MethodPatch, "/repos/"+repo+"/branch_protections/main", protection)
	if err != nil || (status != http.StatusOK && status != http.StatusNoContent) {
		return fmt.Errorf("patch protection: %d %v %.300s", status, err, body)
	}
	return nil
}

func cloneMap(source map[string]any) map[string]any {
	result := map[string]any{}
	for key, value := range source {
		result[key] = value
	}
	return result
}

func forgejoBranchHead(seed seedState, repo, branch string) (string, error) {
	client := newForgejoBasic(seed.ForgejoURL, seed.AdminUser, seed.AdminPassword)
	status, body, err := client.do(http.MethodGet, "/repos/"+repo+"/branches/"+url.PathEscape(branch), nil)
	if err != nil || status != http.StatusOK {
		return "", fmt.Errorf("read branch head: %d %v %.300s", status, err, body)
	}
	value, err := decodeMap(body)
	if err != nil {
		return "", err
	}
	commit := mapValue(value, "commit")
	head := stringValue(commit, "id")
	if head == "" {
		return "", fmt.Errorf("branch head missing: %.300s", body)
	}
	return head, nil
}

func createForgejoFile(seed seedState, repo, branch, path, content string) error {
	client := newForgejoBasic(seed.ForgejoURL, seed.AdminUser, seed.AdminPassword)
	status, body, err := client.do(http.MethodPost, "/repos/"+repo+"/contents/"+path, map[string]any{
		"content": base64.StdEncoding.EncodeToString([]byte(content)), "message": "Probe head move", "branch": branch,
	})
	if err != nil || (status != http.StatusCreated && status != http.StatusOK) {
		return fmt.Errorf("create file on branch: %d %v %.300s", status, err, body)
	}
	return nil
}

func exerciseBotPushRequest(admin, botClient *apiClient, seed seedState) error {
	root, err := os.MkdirTemp("", "compose-bot.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	repoDir := filepath.Join(root, "repo")
	adminAuth := base64.StdEncoding.EncodeToString([]byte(seed.AdminUser + ":" + seed.AdminPassword))
	cloneEnv := append([]string{}, os.Environ()...)
	cloneEnv = append(cloneEnv, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+adminAuth, "GIT_TERMINAL_PROMPT=0")
	clone := exec.Command("git", "clone", "-q", seed.RepositoryURL, repoDir)
	clone.Env = cloneEnv
	if output, err := clone.CombinedOutput(); err != nil {
		return fmt.Errorf("bot clone: %w: %s", err, output)
	}
	checkout := exec.Command("git", "-C", repoDir, "checkout", "-qb", "bot/compose-probe")
	if output, err := checkout.CombinedOutput(); err != nil {
		return fmt.Errorf("bot branch: %w: %s", err, output)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "bot-probe.txt"), []byte("bot probe\n"), 0644); err != nil {
		return err
	}
	if output, err := exec.Command("git", "-C", repoDir, "add", "bot-probe.txt").CombinedOutput(); err != nil {
		return fmt.Errorf("bot add: %w: %s", err, output)
	}
	commit := exec.Command("git", "-C", repoDir, "-c", "user.name=Compose Probe", "-c", "user.email=probe@example.invalid", "commit", "-qm", "Compose bot probe")
	if output, err := commit.CombinedOutput(); err != nil {
		return fmt.Errorf("bot commit: %w: %s", err, output)
	}
	headOutput, err := exec.Command("git", "-C", repoDir, "rev-parse", "HEAD").Output()
	if err != nil {
		return err
	}
	head := strings.TrimSpace(string(headOutput))
	status, body, err := botClient.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/bot/push-grants", map[string]any{"branch": "bot/compose-probe", "ttlSeconds": 120}, nil)
	if err != nil || status != http.StatusCreated {
		return fmt.Errorf("bot push grant: %d %v %.300s", status, err, body)
	}
	grant, err := decodeMap(body)
	if err != nil {
		return err
	}
	grantToken := stringValue(grant, "gitToken")
	grantURL := stringValue(grant, "gitURL")
	if grantToken == "" || grantURL == "" {
		return fmt.Errorf("bot grant missing fields: %.300s", body)
	}
	push := exec.Command("git", "-C", repoDir, "-c", "http.extraHeader=Authorization: Bearer "+grantToken, "push", "-q", grantURL, "HEAD:refs/heads/bot/compose-probe")
	push.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if output, err := push.CombinedOutput(); err != nil {
		return fmt.Errorf("bot push: %w: %s", err, output)
	}
	status, body, err = botClient.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/bot/requests", map[string]any{"branch": "bot/compose-probe", "headCommit": head, "title": "Compose bot probe"}, nil)
	if err != nil || (status != http.StatusCreated && status != http.StatusOK) {
		return fmt.Errorf("bot request: %d %v %.300s", status, err, body)
	}
	requestValue, _ := decodeMap(body)
	prNumber, _ := requestValue["pullRequestNumber"].(float64)
	if prNumber < 1 {
		return fmt.Errorf("bot request missing PR: %.300s", body)
	}
	status, body, err = botClient.do(http.MethodPost, "/v1/projects/"+seed.ProjectID+"/bot/comments", map[string]any{
		"targetType": "pull", "number": int64(prNumber), "body": "compose bot probe comment",
	}, nil)
	if err != nil || (status != http.StatusCreated && status != http.StatusOK) {
		return fmt.Errorf("bot comment: %d %v %.300s", status, err, body)
	}
	status, body, err = botClient.do(http.MethodGet, fmt.Sprintf("/v1/projects/%s/bot/pulls/%d", seed.ProjectID, int64(prNumber)), nil, nil)
	if err != nil || status != http.StatusOK {
		return fmt.Errorf("bot pull read: %d %v %.300s", status, err, body)
	}
	return nil
}
