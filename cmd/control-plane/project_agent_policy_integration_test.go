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

const policyTestRole = `apiVersion: agent-platform.dev/v1alpha1
kind: AgentRole
id: developer
status: enforced-contract
capabilities:
  requiredModel: [coding, tool-use, structured-output]
writeScopes:
  allowed: ["cmd/**", "tests/**", "openspec/changes/**"]
  protected: ["openspec/specs/**", "docs/product/roadmap.yaml", "docs/governance/policy.yaml", ".agents/roles/**", ".agent-platform/agents.yml", "project.yaml"]
`

func policyProjectInput(id, repositoryURL, sourceRevision string) projectInput {
	roleRaw, _ := json.Marshal(policyTestRole)
	policyRaw, _ := json.Marshal(policyTestDocument("disposable-fixture", "developer", `"cmd/**", "tests/**", "openspec/changes/**"`))
	return projectInput{ID: id, RepositoryURL: repositoryURL, CredentialRef: "none", StableBranch: "main", SourceRevision: sourceRevision, AgentPolicy: policyRaw, Roles: map[string]json.RawMessage{"developer": roleRaw}}
}

func policyModelInput(id, providerID, slug string) modelInput {
	return modelInput{ID: id, ProviderID: providerID, ModelSlug: slug, Enabled: true, Capabilities: []string{"coding", "tool-use", "structured-output"}}
}

func policyTestDocument(profile string, role string, allowed string) string {
	return `version: 1
runtime:
  kind: opencode
  version: 2.4.1
  isolationProfile: ` + profile + `
workloadRoles:
  planning: ` + role + `
  development: ` + role + `
  bugfix: ` + role + `
protectedPaths: ["openspec/specs/**", "docs/product/roadmap.yaml", "docs/governance/policy.yaml"]
agents:
  ` + role + `:
    requiredModel: [coding, tool-use, structured-output]
    allowedPaths: [` + allowed + `]
    protectedPaths: ["openspec/specs/**", "docs/product/roadmap.yaml", "docs/governance/policy.yaml", ".agents/roles/**", ".agent-platform/agents.yml", "project.yaml"]
    readOnly: false
    tools: [read, edit, write, bash, glob, grep]
    secretRefs: []
    policies:
      work: repository-work-v1
      sandbox: execution-isolation-v1
`
}

func TestPostgresProjectAgentPolicy(t *testing.T) {
	databaseURL := os.Getenv("AP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	db, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.ControlPlane{AdminToken: "admin", ChatGPTCredentialKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), ForgejoURL: "https://example.invalid", ForgejoAuthorization: "token fixture", ForgejoCommitName: "Fixture Service", ForgejoCommitEmail: "service@example.invalid"}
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
	const sha = "1111111111111111111111111111111111111111"
	sealed, err := (&api{cfg: cfg}).sealTokens(chatGPTTokens{AccessToken: "fixture-access", RefreshToken: "fixture-refresh", IDToken: "fixture-id", Scope: chatGPTScope, ExpiresIn: 3600})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(context.Background(), `INSERT INTO chatgpt_connections(id,client_id,host_id,subject,email,scopes,token_ciphertext,expires_at,revision) VALUES('default','oaiapp_fixture','urn:uuid:fixture','subject','fixture@example.invalid',ARRAY['chatgpt.tokens.use.direct'],$1,now()+interval '1 hour',1) ON CONFLICT(id) DO UPDATE SET token_ciphertext=EXCLUDED.token_ciphertext,expires_at=now()+interval '1 hour',connected=true`, sealed); err != nil {
		t.Fatal(err)
	}

	// Model capabilities, revisions, validation and authorization.
	if got := call("POST", "/v1/models", "worker", map[string]any{"id": "policy-bad-auth", "modelSlug": "x", "enabled": true}).Code; got != 401 {
		t.Fatalf("unauthorized model create status %d", got)
	}
	if got := call("POST", "/v1/models", "admin", map[string]any{"id": "policy-invalid", "modelSlug": "x", "enabled": true, "capabilities": []string{"telepathy"}}); got.Code != 400 || !strings.Contains(got.Body.String(), "unknown_capability") {
		t.Fatalf("unknown capability status %d: %s", got.Code, got.Body.String())
	}
	createdModel := call("POST", "/v1/models", "admin", map[string]any{"id": "policy-compatible", "modelSlug": "gpt-code", "enabled": true, "capabilities": []string{"coding", "tool-use", "structured-output"}})
	if createdModel.Code != 201 || !strings.Contains(createdModel.Body.String(), `"capacityRevision"`) && !strings.Contains(createdModel.Body.String(), `"capabilityRevision":1`) {
		t.Fatalf("model capability create %d: %s", createdModel.Code, createdModel.Body.String())
	}
	listed := call("GET", "/v1/models", "admin", nil)
	if listed.Code != 200 || !strings.Contains(listed.Body.String(), `"capabilities":["coding","structured-output","tool-use"]`) {
		t.Fatalf("model capability list %d: %s", listed.Code, listed.Body.String())
	}
	if got := call("PUT", "/v1/models/policy-compatible", "worker", map[string]any{"modelSlug": "gpt-code", "enabled": false}).Code; got != 401 {
		t.Fatalf("unauthorized model update status %d", got)
	}
	if got := call("PUT", "/v1/models/policy-compatible", "admin", map[string]any{"modelSlug": "gpt-code", "enabled": true, "capabilities": []string{"unknown"}}); got.Code != 400 {
		t.Fatalf("invalid capability update status %d", got.Code)
	}
	updatedModel := call("PUT", "/v1/models/policy-compatible", "admin", map[string]any{"modelSlug": "gpt-code", "enabled": true, "capabilities": []string{"coding", "tool-use", "structured-output", "long-context"}})
	if updatedModel.Code != 200 || !strings.Contains(updatedModel.Body.String(), `"capabilityRevision":2`) || !strings.Contains(updatedModel.Body.String(), `"revision":2`) {
		t.Fatalf("model capability update %d: %s", updatedModel.Code, updatedModel.Body.String())
	}
	disabled := call("PUT", "/v1/models/policy-compatible", "admin", map[string]any{"modelSlug": "gpt-code", "enabled": false})
	if disabled.Code != 200 || !strings.Contains(disabled.Body.String(), `"enabled":false`) {
		t.Fatalf("model disable %d: %s", disabled.Code, disabled.Body.String())
	}
	if got := call("PUT", "/v1/models/policy-compatible", "admin", map[string]any{"modelSlug": "gpt-code", "enabled": true, "capabilities": []string{"coding", "tool-use", "structured-output", "long-context"}}); got.Code != 200 {
		t.Fatalf("model re-enable status %d", got.Code)
	}

	// Project registration rejects malformed role/policy without creating a usable record.
	projectBody := func(id, profile, role, allowed, capability string) map[string]any {
		roleDoc := strings.ReplaceAll(policyTestRole, "[coding, tool-use, structured-output]", "["+capability+"]")
		if allowed == "MISSING" {
			roleDoc = strings.ReplaceAll(roleDoc, `allowed: ["cmd/**", "tests/**", "openspec/changes/**"]`, "allowed: []")
		}
		if allowed != "" && allowed != "MISSING" {
			roleDoc = strings.ReplaceAll(roleDoc, `allowed: ["cmd/**", "tests/**", "openspec/changes/**"]`, `allowed: ["`+allowed+`"]`)
		}
		return map[string]any{
			"id": id, "repositoryUrl": "https://example.invalid/fixture/" + id, "credentialRef": "none", "stableBranch": "main", "sourceRevision": sha,
			"roles":       map[string]any{"developer": roleDoc},
			"agentPolicy": policyTestDocument(profile, role, `"cmd/**", "tests/**", "openspec/changes/**"`),
		}
	}
	for name, body := range map[string]map[string]any{
		"unknown capability":  projectBody("policy-bad-cap", "disposable-fixture", "developer", "", "telepathy"),
		"missing scope":       projectBody("policy-bad-scope", "disposable-fixture", "developer", "MISSING", "coding"),
		"traversal path":      projectBody("policy-bad-path", "disposable-fixture", "developer", "../escape/**", "coding"),
		"unsupported profile": projectBody("policy-bad-profile", "unconfined", "developer", "", "coding"),
		"unknown role":        projectBody("policy-bad-role", "disposable-fixture", "ghost", "", "coding"),
	} {
		resp := call("POST", "/v1/projects", "admin", body)
		if resp.Code != 400 || !strings.Contains(resp.Body.String(), `"detail"`) {
			t.Fatalf("%s registration %d: %s", name, resp.Code, resp.Body.String())
		}
		var count int
		id, _ := body["id"].(string)
		if err := db.QueryRow(context.Background(), `SELECT count(*) FROM projects WHERE id=$1`, id).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s created usable project record: count=%d err=%v", name, count, err)
		}
	}
	validProject := policyTestDocument("disposable-fixture", "developer", `"cmd/**", "tests/**", "openspec/changes/**"`)
	if got := call("POST", "/v1/projects", "admin", map[string]any{
		"id": "policy-project", "repositoryUrl": "https://example.invalid/fixture/policy-project", "credentialRef": "none", "stableBranch": "main", "sourceRevision": sha,
		"roles": map[string]any{"developer": policyTestRole}, "agentPolicy": validProject,
	}); got.Code != 201 {
		t.Fatalf("valid project registration %d: %s", got.Code, got.Body.String())
	}
	var storedPolicy, storedRoles int
	if err := db.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM project_agent_policies WHERE project_id='policy-project'),(SELECT count(*) FROM project_roles WHERE project_id='policy-project')`).Scan(&storedPolicy, &storedRoles); err != nil || storedPolicy != 1 || storedRoles != 1 {
		t.Fatalf("stored policy/roles = %d/%d err=%v", storedPolicy, storedRoles, err)
	}

	workerFor := func(t *testing.T) (string, string) {
		t.Helper()
		created := call("POST", "/v1/workers", "admin", map[string]string{})
		if created.Code != 201 {
			t.Fatalf("worker create %d", created.Code)
		}
		var worker struct{ ID, WorkerToken string }
		if err := json.Unmarshal(created.Body.Bytes(), &worker); err != nil {
			t.Fatal(err)
		}
		if got := call("POST", "/v1/workers/"+worker.ID+"/register", worker.WorkerToken, map[string]any{"capabilities": map[string]string{"runtime": "opencode", "environment": "nix-flake", "profile": "disposable-fixture"}}); got.Code != 200 {
			t.Fatalf("worker register %d: %s", got.Code, got.Body.String())
		}
		if got := call("POST", "/v1/workers/"+worker.ID+"/active", "admin", nil); got.Code != 200 {
			t.Fatalf("worker activate %d", got.Code)
		}
		return worker.ID, worker.WorkerToken
	}
	workerID, workerToken := workerFor(t)
	if got := call("PUT", "/v1/projects/policy-project/models/development", "admin", map[string]string{"modelId": "policy-compatible"}); got.Code != 200 {
		t.Fatalf("mapping %d: %s", got.Code, got.Body.String())
	}

	// Incompatible model: no claim, task issue idempotent.
	if got := call("POST", "/v1/models", "admin", map[string]any{"id": "policy-incompatible", "modelSlug": "gpt-review", "enabled": true, "capabilities": []string{"review"}}); got.Code != 201 {
		t.Fatalf("incompatible model create %d", got.Code)
	}
	if got := call("PUT", "/v1/projects/policy-project/models/bugfix", "admin", map[string]string{"modelId": "policy-incompatible"}); got.Code != 200 {
		t.Fatalf("bugfix mapping %d", got.Code)
	}
	definition := json.RawMessage(`{"id":"policy-incompatible-task","revision":1,"projectId":"policy-project","scope":"Fix one bug","workloadKind":"bugfix"}`)
	if got := call("POST", "/v1/projects/policy-project/tasks", "admin", taskInput{ID: "policy-incompatible-task", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: definition}); got.Code != 201 {
		t.Fatalf("incompatible task create %d: %s", got.Code, got.Body.String())
	}
	firstClaim := call("POST", "/v1/workers/"+workerID+"/claim", workerToken, nil)
	if firstClaim.Code != 409 || !strings.Contains(firstClaim.Body.String(), `"error":"model_capability_mismatch"`) {
		t.Fatalf("incompatible claim %d: %s", firstClaim.Code, firstClaim.Body.String())
	}
	var claimFailure struct {
		IssueID string `json:"issueId"`
	}
	if err := json.Unmarshal(firstClaim.Body.Bytes(), &claimFailure); err != nil || claimFailure.IssueID == "" {
		t.Fatalf("missing issue id: %s", firstClaim.Body.String())
	}
	secondClaim := call("POST", "/v1/workers/"+workerID+"/claim", workerToken, nil)
	if secondClaim.Code != 204 {
		t.Fatalf("open-issue job was not skipped: %d %s", secondClaim.Code, secondClaim.Body.String())
	}
	var issueCount int
	var issueKind, issueSeverity, issueCapability string
	if err := db.QueryRow(context.Background(), `SELECT count(*),min(kind),min(severity),min(capability) FROM issues WHERE id=$1`, claimFailure.IssueID).Scan(&issueCount, &issueKind, &issueSeverity, &issueCapability); err != nil || issueCount != 1 || issueKind != "task" || issueSeverity != "error" || !strings.Contains(issueCapability, "coding") {
		t.Fatalf("capability issue record = %d/%s/%s/%s err=%v", issueCount, issueKind, issueSeverity, issueCapability, err)
	}
	var attemptsForIncompatible int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM attempts WHERE job_id=(SELECT id FROM jobs WHERE task_id='policy-incompatible-task')`).Scan(&attemptsForIncompatible); err != nil || attemptsForIncompatible != 0 {
		t.Fatalf("incompatible claim created attempts: %d err=%v", attemptsForIncompatible, err)
	}
	// Disabled model also blocks with a task issue.
	disabledModel := call("POST", "/v1/models", "admin", map[string]any{"id": "policy-disabled", "modelSlug": "gpt-disabled", "enabled": true, "capabilities": []string{"coding", "tool-use", "structured-output"}})
	if disabledModel.Code != 201 {
		t.Fatalf("disabled model create %d", disabledModel.Code)
	}
	if got := call("PUT", "/v1/projects/policy-project/models/planning", "admin", map[string]string{"modelId": "policy-disabled"}); got.Code != 200 {
		t.Fatalf("planning mapping %d", got.Code)
	}
	if _, err := db.Exec(context.Background(), `UPDATE model_catalog SET enabled=false WHERE id='policy-disabled'`); err != nil {
		t.Fatal(err)
	}
	disabledDefinition := json.RawMessage(`{"id":"policy-disabled-task","revision":1,"projectId":"policy-project","scope":"Plan work","workloadKind":"planning"}`)
	if got := call("POST", "/v1/projects/policy-project/tasks", "admin", taskInput{ID: "policy-disabled-task", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: disabledDefinition}); got.Code != 201 {
		t.Fatalf("disabled task create %d: %s", got.Code, got.Body.String())
	}
	if got := call("POST", "/v1/workers/"+workerID+"/claim", workerToken, nil); got.Code != 409 || !strings.Contains(got.Body.String(), `"error":"model_mapping_unavailable"`) {
		t.Fatalf("disabled model claim %d: %s", got.Code, got.Body.String())
	}
	// Role unavailable blocks with a task issue.
	roleDefinition := json.RawMessage(`{"id":"policy-role-task","revision":1,"projectId":"policy-project","scope":"Plan work","workloadKind":"planning","role":"unknown-role"}`)
	if got := call("POST", "/v1/projects/policy-project/tasks", "admin", taskInput{ID: "policy-role-task", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: roleDefinition}); got.Code != 201 {
		t.Fatalf("role task create %d: %s", got.Code, got.Body.String())
	}
	// Restore planning mapping to a compatible model before the role-unavailable test.
	if got := call("POST", "/v1/models", "admin", map[string]any{"id": "policy-planning", "modelSlug": "gpt-plan", "enabled": true, "capabilities": []string{"coding", "tool-use", "structured-output"}}); got.Code != 201 {
		t.Fatalf("planning model create %d", got.Code)
	}
	if got := call("PUT", "/v1/projects/policy-project/models/planning", "admin", map[string]string{"modelId": "policy-planning"}); got.Code != 200 {
		t.Fatalf("planning remap %d", got.Code)
	}
	if got := call("POST", "/v1/workers/"+workerID+"/claim", workerToken, nil); got.Code != 409 || !strings.Contains(got.Body.String(), `"error":"role_unavailable"`) {
		t.Fatalf("role unavailable claim %d: %s", got.Code, got.Body.String())
	}

	// Compatible claim pins role/capability revisions and survives later mapping/capability changes.
	compatibleDefinition := json.RawMessage(`{"id":"policy-compatible-task","revision":1,"projectId":"policy-project","scope":"Change code","workloadKind":"development"}`)
	compatibleTask := call("POST", "/v1/projects/policy-project/tasks", "admin", taskInput{ID: "policy-compatible-task", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: compatibleDefinition})
	if compatibleTask.Code != 201 {
		t.Fatalf("compatible task create %d: %s", compatibleTask.Code, compatibleTask.Body.String())
	}
	var compatibleJob struct {
		JobID string `json:"jobId"`
	}
	_ = json.Unmarshal(compatibleTask.Body.Bytes(), &compatibleJob)
	claimResp := call("POST", "/v1/workers/"+workerID+"/claim", workerToken, nil)
	if claimResp.Code != 200 {
		t.Fatalf("compatible claim %d: %s", claimResp.Code, claimResp.Body.String())
	}
	var compatibleClaim struct {
		JobID                 string   `json:"jobId"`
		AttemptID             string   `json:"attemptId"`
		FencingToken          int64    `json:"fencingToken"`
		RoleID                string   `json:"roleId"`
		RoleRevision          int64    `json:"roleRevision"`
		CapabilityRevision    int64    `json:"capabilityRevision"`
		ProjectPolicyRevision int64    `json:"projectPolicyRevision"`
		AllowedPaths          []string `json:"allowedPaths"`
		ProtectedPaths        []string `json:"protectedPaths"`
		Tools                 []string `json:"tools"`
		SecretRefs            []string `json:"secretRefs"`
	}
	if err := json.Unmarshal(claimResp.Body.Bytes(), &compatibleClaim); err != nil {
		t.Fatal(err)
	}
	if compatibleClaim.RoleID != "developer" || compatibleClaim.RoleRevision != 1 || compatibleClaim.CapabilityRevision != 3 || compatibleClaim.ProjectPolicyRevision != 1 || len(compatibleClaim.AllowedPaths) == 0 || len(compatibleClaim.ProtectedPaths) == 0 || len(compatibleClaim.Tools) == 0 {
		t.Fatalf("claim did not pin policy: %s", claimResp.Body.String())
	}
	if compatibleClaim.JobID != compatibleJob.JobID {
		t.Fatalf("claimed wrong job %s", compatibleClaim.JobID)
	}
	// Change capabilities and mapping after claim; the old attempt remains pinned.
	if got := call("PUT", "/v1/models/policy-compatible", "admin", map[string]any{"modelSlug": "gpt-code", "enabled": true, "capabilities": []string{"review"}}); got.Code != 200 {
		t.Fatalf("post-claim capability update %d", got.Code)
	}
	var pinnedRoleRevision, pinnedCapabilityRevision int64
	var pinnedSnapshot []byte
	if err := db.QueryRow(context.Background(), `SELECT role_revision,capability_revision,role_snapshot FROM attempts WHERE id=$1`, compatibleClaim.AttemptID).Scan(&pinnedRoleRevision, &pinnedCapabilityRevision, &pinnedSnapshot); err != nil || pinnedRoleRevision != 1 || pinnedCapabilityRevision != 3 || !strings.Contains(string(pinnedSnapshot), `"requiredCapabilities"`) || !strings.Contains(string(pinnedSnapshot), `"coding"`) || !strings.Contains(string(pinnedSnapshot), `"tool-use"`) {
		t.Fatalf("attempt did not pin role/capabilities: %d/%d %s err=%v", pinnedRoleRevision, pinnedCapabilityRevision, string(pinnedSnapshot), err)
	}
	completePinned := call("POST", "/v1/attempts/"+compatibleClaim.AttemptID+"/complete", workerToken, map[string]any{"fencingToken": compatibleClaim.FencingToken, "exitStatus": 0, "result": map[string]any{"changedFiles": []string{"cmd/main.go"}, "headCommit": sha}})
	if completePinned.Code != 200 || !strings.Contains(completePinned.Body.String(), `"executionState":"implemented"`) {
		t.Fatalf("pinned attempt completion %d: %s", completePinned.Code, completePinned.Body.String())
	}

	// Protected-path guard and explicit approval.
	guardTask := func(id string, auths any) (string, string, int64) {
		t.Helper()
		definition := map[string]any{"id": id, "revision": 1, "projectId": "policy-project", "scope": "Edit files", "workloadKind": "development"}
		if auths != nil {
			definition["protectedPathAuthorizations"] = auths
		}
		raw, _ := json.Marshal(definition)
		created := call("POST", "/v1/projects/policy-project/tasks", "admin", taskInput{ID: id, Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: raw})
		if created.Code != 201 {
			t.Fatalf("guard task %s create %d: %s", id, created.Code, created.Body.String())
		}
		// Use a fresh compatible model mapping for each guard task.
		if got := call("POST", "/v1/models", "admin", map[string]any{"id": "policy-code-" + id, "modelSlug": "gpt-code", "enabled": true, "capabilities": []string{"coding", "tool-use", "structured-output"}}); got.Code != 201 {
			t.Fatalf("guard model create %d: %s", got.Code, got.Body.String())
		}
		if got := call("PUT", "/v1/projects/policy-project/models/development", "admin", map[string]string{"modelId": "policy-code-" + id}); got.Code != 200 {
			t.Fatalf("guard mapping %d", got.Code)
		}
		claimed := call("POST", "/v1/workers/"+workerID+"/claim", workerToken, nil)
		if claimed.Code != 200 {
			t.Fatalf("guard claim %d: %s", claimed.Code, claimed.Body.String())
		}
		var got struct {
			JobID        string `json:"jobId"`
			AttemptID    string `json:"attemptId"`
			FencingToken int64  `json:"fencingToken"`
		}
		if err := json.Unmarshal(claimed.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got.AttemptID, got.JobID, got.FencingToken
	}
	for _, protectedPath := range []string{"openspec/specs/spec.md", "docs/product/roadmap.yaml", "docs/governance/policy.yaml", ".agent-platform/agents.yml", "project.yaml"} {
		id := "guard-" + strings.NewReplacer("/", "-", ".", "").Replace(protectedPath)
		attemptID, jobID, fencing := guardTask(id, nil)
		completed := call("POST", "/v1/attempts/"+attemptID+"/complete", workerToken, map[string]any{"fencingToken": fencing, "exitStatus": 0, "result": map[string]any{"changedFiles": []string{protectedPath}, "headCommit": sha}})
		if completed.Code != 200 || !strings.Contains(completed.Body.String(), `"executionState":"failed"`) {
			t.Fatalf("protected edit %s completion %d: %s", protectedPath, completed.Code, completed.Body.String())
		}
		var issueKind, issueStatus string
		err := db.QueryRow(context.Background(), `SELECT kind,status FROM issues WHERE attempt_id=$1 AND capability='protected-path'`, attemptID).Scan(&issueKind, &issueStatus)
		if err != nil || issueKind != "spec" || issueStatus != "open" {
			t.Fatalf("protected edit issue %s: kind=%s status=%s err=%v", protectedPath, issueKind, issueStatus, err)
		}
		var execution, integration string
		if err := db.QueryRow(context.Background(), `SELECT execution_state,integration_state FROM jobs WHERE id=$1`, jobID).Scan(&execution, &integration); err != nil || execution != "failed" || integration != "blocked" {
			t.Fatalf("protected job state %s/%s err=%v", execution, integration, err)
		}
		if got := call("POST", "/v1/jobs/"+jobID+"/publish", "admin", publicationInput{Branch: "ap-" + jobID, HeadCommit: sha, Title: "should not publish"}); got.Code == 201 || got.Code == 200 {
			t.Fatalf("protected edit published: %d %s", got.Code, got.Body.String())
		}
	}
	// Authorized protected update with matching path and revision succeeds.
	authorizedAuth := []map[string]string{{"path": "docs/product/roadmap.yaml", "baseRevision": sha, "changeId": "04-project-agent-policy"}}
	authorizedAttempt, _, authorizedFencing := guardTask("guard-authorized", authorizedAuth)
	authorized := call("POST", "/v1/attempts/"+authorizedAttempt+"/complete", workerToken, map[string]any{"fencingToken": authorizedFencing, "exitStatus": 0, "result": map[string]any{"changedFiles": []string{"docs/product/roadmap.yaml"}, "headCommit": sha}})
	if authorized.Code != 200 || !strings.Contains(authorized.Body.String(), `"executionState":"implemented"`) {
		t.Fatalf("authorized protected update %d: %s", authorized.Code, authorized.Body.String())
	}
	// Blanket/glob-like or wrong-revision authorization is rejected at task creation.
	badDefinition := json.RawMessage(`{"id":"guard-bad-auth","revision":1,"projectId":"policy-project","scope":"Bad","workloadKind":"development","protectedPathAuthorizations":[{"path":"docs/product/*.yaml","baseRevision":"` + sha + `","changeId":"x"}]}`)
	if got := call("POST", "/v1/projects/policy-project/tasks", "admin", taskInput{ID: "guard-bad-auth", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: badDefinition}); got.Code != 400 {
		t.Fatalf("glob protected authorization accepted: %d", got.Code)
	}
	wrongRevision := json.RawMessage(`{"id":"guard-wrong-rev","revision":1,"projectId":"policy-project","scope":"Wrong","workloadKind":"development","protectedPathAuthorizations":[{"path":"docs/product/roadmap.yaml","baseRevision":"2222222222222222222222222222222222222222","changeId":"x"}]}`)
	if got := call("POST", "/v1/projects/policy-project/tasks", "admin", taskInput{ID: "guard-wrong-rev", Revision: 1, SourceCommit: sha, Bootstrap: true, Definition: wrongRevision}); got.Code != 400 {
		t.Fatalf("wrong revision protected authorization accepted: %d", got.Code)
	}

	// Issue API authorization, detail, task/job/setup views, persistence and resolution.
	issueList := call("GET", "/v1/issues?status=open", "admin", nil)
	if issueList.Code != 200 || !strings.Contains(issueList.Body.String(), claimFailure.IssueID) {
		t.Fatalf("issue list %d: %s", issueList.Code, issueList.Body.String())
	}
	if got := call("GET", "/v1/issues/"+claimFailure.IssueID, "worker", nil).Code; got != 401 {
		t.Fatalf("unauthorized issue detail status %d", got)
	}
	if got := call("POST", "/v1/issues/"+claimFailure.IssueID+"/resolve", "worker", map[string]string{"resolution": "x"}).Code; got != 401 {
		t.Fatalf("unauthorized issue resolve status %d", got)
	}
	taskView := call("GET", "/v1/tasks/policy-incompatible-task", "admin", nil)
	if taskView.Code != 200 || !strings.Contains(taskView.Body.String(), claimFailure.IssueID) {
		t.Fatalf("task view missing issue %d: %s", taskView.Code, taskView.Body.String())
	}
	var incompatibleJobID string
	if err := db.QueryRow(context.Background(), `SELECT id FROM jobs WHERE task_id='policy-incompatible-task' LIMIT 1`).Scan(&incompatibleJobID); err != nil {
		t.Fatal(err)
	}
	jobView := call("GET", "/v1/jobs/"+incompatibleJobID, "admin", nil)
	if jobView.Code != 200 || !strings.Contains(jobView.Body.String(), claimFailure.IssueID) {
		t.Fatalf("job view missing issue %d: %s", jobView.Code, jobView.Body.String())
	}
	setupView := call("GET", "/v1/setup-status", "admin", nil)
	if setupView.Code != 200 || !strings.Contains(setupView.Body.String(), `"openIssues"`) || !strings.Contains(setupView.Body.String(), claimFailure.IssueID) {
		t.Fatalf("setup status missing open issues %d: %s", setupView.Code, setupView.Body.String())
	}
	resolved := call("POST", "/v1/issues/"+claimFailure.IssueID+"/resolve", "admin", map[string]string{"resolution": "Use a coding model", "resultingRevision": sha})
	if resolved.Code != 200 || !strings.Contains(resolved.Body.String(), `"status":"resolved"`) || !strings.Contains(resolved.Body.String(), `"resolvedBy":"legacy-admin"`) || !strings.Contains(resolved.Body.String(), sha) {
		t.Fatalf("issue resolve %d: %s", resolved.Code, resolved.Body.String())
	}
	if got := call("POST", "/v1/issues/"+claimFailure.IssueID+"/resolve", "admin", map[string]string{"resolution": "again"}); got.Code != 409 {
		t.Fatalf("second issue resolve status %d", got.Code)
	}
	detail := call("GET", "/v1/issues/"+claimFailure.IssueID, "admin", nil)
	if detail.Code != 200 || !strings.Contains(detail.Body.String(), `"resolution":"Use a coding model"`) || strings.Contains(detail.Body.String(), workerToken) {
		t.Fatalf("resolved issue detail %d: %s", detail.Code, detail.Body.String())
	}
	repeated := call("POST", "/v1/workers/"+workerID+"/claim", workerToken, nil)
	var repeatedFailure struct {
		IssueID string `json:"issueId"`
	}
	_ = json.Unmarshal(repeated.Body.Bytes(), &repeatedFailure)
	if repeated.Code != 409 || repeatedFailure.IssueID != claimFailure.IssueID {
		t.Fatalf("repeated capability issue was not idempotent: %d %s", repeated.Code, repeated.Body.String())
	}
	var reopenedStatus string
	if err := db.QueryRow(context.Background(), `SELECT status FROM issues WHERE id=$1`, claimFailure.IssueID).Scan(&reopenedStatus); err != nil || reopenedStatus != "open" {
		t.Fatalf("repeated issue did not reopen same record: %s %v", reopenedStatus, err)
	}
	var issueEvidenceText string
	if err := db.QueryRow(context.Background(), `SELECT coalesce(string_agg(evidence::text,''), '') FROM issues`).Scan(&issueEvidenceText); err != nil || strings.Contains(issueEvidenceText, workerToken) || strings.Contains(issueEvidenceText, "deepseek-fixture-key") {
		t.Fatalf("issue evidence leaked credentials or unreadable: %v", err)
	}
}
