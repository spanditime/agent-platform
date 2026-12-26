package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/spanditime/agent-platform/internal/adapters/forgejo"
	"github.com/spanditime/agent-platform/internal/domain/agentpolicy"
	"github.com/spanditime/agent-platform/internal/domain/changequeue"
)

const leaseDuration = 2 * time.Minute

func reconcileExpired(r *http.Request, tx pgx.Tx) error {
	rows, err := tx.Query(r.Context(), `SELECT job_id,attempt_id FROM leases WHERE expires_at<=now() FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return err
	}
	type expired struct{ job, attempt string }
	var items []expired
	for rows.Next() {
		var item expired
		if err := rows.Scan(&item.job, &item.attempt); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, item := range items {
		if _, err = tx.Exec(r.Context(), `UPDATE attempts SET state='reconciling' WHERE id=$1 AND state='running'`, item.attempt); err != nil {
			return err
		}
		if _, err = tx.Exec(r.Context(), `UPDATE jobs SET execution_state='stale',integration_state='reconciling',updated_at=now() WHERE id=$1`, item.job); err != nil {
			return err
		}
		if _, err = tx.Exec(r.Context(), `DELETE FROM leases WHERE attempt_id=$1`, item.attempt); err != nil {
			return err
		}
	}
	return nil
}

type leaseInput struct {
	FencingToken int64 `json:"fencingToken"`
}
type completeInput struct {
	FencingToken int64           `json:"fencingToken"`
	ExitStatus   int             `json:"exitStatus"`
	Result       json.RawMessage `json:"result"`
}

type roleSnapshot struct {
	ID                   string                    `json:"id"`
	Revision             int64                     `json:"revision"`
	RequiredCapabilities []string                  `json:"requiredCapabilities"`
	AllowedPaths         []string                  `json:"allowedPaths"`
	ProtectedPaths       []string                  `json:"protectedPaths"`
	ReadOnly             bool                      `json:"readOnly"`
	Tools                []string                  `json:"tools"`
	SecretRefs           []string                  `json:"secretRefs"`
	Policies             agentpolicy.AgentPolicies `json:"policies"`
	Runtime              agentpolicy.Runtime       `json:"runtime"`
}

func writeClaimIssue(w http.ResponseWriter, r *http.Request, tx pgx.Tx, issue issueRecord, code string, extra map[string]any) {
	issueID, err := recordIssue(r.Context(), tx, issue)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	body := map[string]any{"error": code, "issueId": issueID}
	for key, value := range extra {
		body[key] = value
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 409, body)
}

func (a *api) claim(w http.ResponseWriter, r *http.Request) {
	workerID := r.PathValue("id")
	if !equalWorkerID(r, workerID) {
		writeError(w, 403, "wrong_worker")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	if err := reconcileExpired(r, tx); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var registered, workerState string
	if err = tx.QueryRow(r.Context(), `SELECT id,state FROM workers WHERE id=$1 FOR UPDATE`, workerID).Scan(&registered, &workerState); errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "worker_not_found")
		return
	} else if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if workerState != "active" {
		writeError(w, 409, "worker_not_active")
		return
	}
	var jobID, taskID, projectID, baseline, repositoryURL string
	var definition json.RawMessage
	var revision int64
	err = tx.QueryRow(r.Context(), `SELECT j.id,j.task_id,j.task_revision,t.project_id,t.source_commit,p.repository_url,t.definition FROM jobs j JOIN task_definitions t ON t.id=j.task_id AND t.revision=j.task_revision JOIN projects p ON p.id=t.project_id WHERE j.execution_state='ready' AND (j.retry_not_before IS NULL OR j.retry_not_before<=now()) AND NOT EXISTS (SELECT 1 FROM leases l WHERE l.job_id=j.id) AND NOT EXISTS (SELECT 1 FROM issues i WHERE i.job_id=j.id AND i.status='open') ORDER BY j.created_at,j.id FOR UPDATE OF j SKIP LOCKED LIMIT 1`).Scan(&jobID, &taskID, &revision, &projectID, &baseline, &repositoryURL, &definition)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		writeError(w, 204, "no_job")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	kind, valid := taskWorkload(definition)
	if !valid {
		writeError(w, 409, "invalid_workload_kind")
		return
	}
	taskPolicyInput, policyInputErr := parseTaskPolicyInput(definition)
	if policyInputErr != nil {
		writeValidationError(w, policyInputErr)
		return
	}
	var workloadRolesRaw, runtimeRaw []byte
	var policyRevision int64
	err = tx.QueryRow(r.Context(), `SELECT workload_roles,runtime,revision FROM project_agent_policies WHERE project_id=$1 FOR SHARE`, projectID).Scan(&workloadRolesRaw, &runtimeRaw, &policyRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		issue := issueRecord{IssueKey: "claim:" + taskID + ":" + jobID + ":agent-policy-missing", Kind: "task", Severity: "error", ProjectID: projectID, TaskID: taskID, TaskRevision: revision, JobID: jobID, Capability: "agent-policy", Evidence: map[string]any{"reason": "agent_policy_missing", "projectId": projectID}}
		writeClaimIssue(w, r, tx, issue, "agent_policy_missing", nil)
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	workloadRoles := map[string]string{}
	if json.Unmarshal(workloadRolesRaw, &workloadRoles) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var runtimeConfig agentpolicy.Runtime
	if json.Unmarshal(runtimeRaw, &runtimeConfig) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if runtimeConfig.Kind != "opencode" {
		issue := issueRecord{IssueKey: "claim:" + taskID + ":" + jobID + ":runtime-unavailable", Kind: "task", Severity: "error", ProjectID: projectID, TaskID: taskID, TaskRevision: revision, JobID: jobID, Capability: "runtime", Evidence: map[string]any{"reason": "unsupported_runtime_profile", "runtime": runtimeConfig}}
		writeClaimIssue(w, r, tx, issue, "unsupported_runtime_profile", nil)
		return
	}
	roleID := taskPolicyInput.Role
	if roleID == "" {
		roleID = workloadRoles[kind]
	}
	if roleID == "" {
		switch kind {
		case "planning":
			roleID = "requirements-analyst"
		default:
			roleID = "developer"
		}
	}
	var requiredRaw, allowedRaw, protectedRaw, toolsRaw, secretsRaw []byte
	var roleRevision int64
	var readOnly bool
	var workPolicy, sandboxPolicy string
	err = tx.QueryRow(r.Context(), `SELECT required_capabilities,allowed_paths,protected_paths,read_only,tools,secret_refs,work_policy,sandbox_policy,revision FROM project_roles WHERE project_id=$1 AND role_id=$2 FOR SHARE`, projectID, roleID).Scan(&requiredRaw, &allowedRaw, &protectedRaw, &readOnly, &toolsRaw, &secretsRaw, &workPolicy, &sandboxPolicy, &roleRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		issue := issueRecord{IssueKey: "claim:" + taskID + ":" + jobID + ":role-unavailable:" + roleID, Kind: "task", Severity: "error", ProjectID: projectID, TaskID: taskID, TaskRevision: revision, JobID: jobID, Capability: roleID, Evidence: map[string]any{"reason": "role_unavailable", "roleId": roleID, "workloadKind": kind}}
		writeClaimIssue(w, r, tx, issue, "role_unavailable", nil)
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var required, allowed, protectedPaths, tools, secrets []string
	if json.Unmarshal(requiredRaw, &required) != nil || json.Unmarshal(allowedRaw, &allowed) != nil || json.Unmarshal(protectedRaw, &protectedPaths) != nil || json.Unmarshal(toolsRaw, &tools) != nil || json.Unmarshal(secretsRaw, &secrets) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if allowed == nil {
		allowed = []string{}
	}
	if tools == nil {
		tools = []string{}
	}
	if secrets == nil {
		secrets = []string{}
	}
	if protectedPaths == nil {
		protectedPaths = []string{}
	}
	var modelID, modelName, providerID string
	var mappingRevision, modelRevision, capabilityRevision int64
	var modelEnabled bool
	var modelExists bool
	err = tx.QueryRow(r.Context(), `SELECT m.model_id,m.revision,c.model_slug,c.revision,c.provider_id,c.enabled,c.capability_revision,c.id IS NOT NULL FROM project_model_mappings m LEFT JOIN model_catalog c ON c.id=m.model_id WHERE m.project_id=$1 AND m.workload_kind=$2`, projectID, kind).Scan(&modelID, &mappingRevision, &modelName, &modelRevision, &providerID, &modelEnabled, &capabilityRevision, &modelExists)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!modelExists || !modelEnabled)) {
		reason := "model_mapping_unavailable"
		if err == nil && modelExists && !modelEnabled {
			reason = "model_disabled"
		}
		issue := issueRecord{IssueKey: "claim:" + taskID + ":" + jobID + ":mapping:" + kind + ":" + reason, Kind: "task", Severity: "error", ProjectID: projectID, TaskID: taskID, TaskRevision: revision, JobID: jobID, Capability: kind, Evidence: map[string]any{"reason": reason, "workloadKind": kind, "roleId": roleID, "modelId": modelID}}
		writeClaimIssue(w, r, tx, issue, "model_mapping_unavailable", nil)
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var capRaw []byte
	if err = tx.QueryRow(r.Context(), `SELECT coalesce(json_agg(capability ORDER BY capability),'[]'::json) FROM model_capabilities WHERE model_id=$1`, modelID).Scan(&capRaw); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	declared := []string{}
	if json.Unmarshal(capRaw, &declared) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	declaredSet := map[string]bool{}
	for _, capability := range declared {
		declaredSet[capability] = true
	}
	missing := []string{}
	for _, capability := range required {
		if !declaredSet[capability] {
			missing = append(missing, capability)
		}
	}
	if len(missing) > 0 {
		issue := issueRecord{IssueKey: "claim:" + taskID + ":" + jobID + ":capability:" + roleID + ":" + modelID + ":" + strings.Join(missing, ","), Kind: "task", Severity: "error", ProjectID: projectID, TaskID: taskID, TaskRevision: revision, JobID: jobID, Capability: strings.Join(missing, ","), Evidence: map[string]any{"reason": "model_capability_mismatch", "roleId": roleID, "modelId": modelID, "modelSlug": modelName, "required": required, "declared": declared, "missing": missing, "capabilityRevision": capabilityRevision}}
		writeClaimIssue(w, r, tx, issue, "model_capability_mismatch", map[string]any{"missingCapabilities": missing})
		return
	}
	listen := a.cfg.ListenAddr
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	host, _, splitErr := net.SplitHostPort(listen)
	if splitErr != nil || host != "127.0.0.1" {
		writeError(w, 503, "fixture_loopback_required")
		return
	}
	var connectionRevision int64
	if providerID == "chatgpt" {
		_, connectionRevision, err = a.freshChatGPTToken(r.Context())
	} else {
		connectionRevision, err = a.apiProviderRevision(r.Context(), providerID)
	}
	if err != nil {
		writeError(w, 409, "provider_connection_unavailable")
		return
	}
	inferenceToken, inferenceHash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	gitCommitName, gitCommitEmail := a.cfg.ForgejoCommitName, a.cfg.ForgejoCommitEmail
	if gitCommitName == "" {
		gitCommitName = "Agent Platform Worker"
	}
	if gitCommitEmail == "" {
		gitCommitEmail = "agent-worker@localhost"
	}
	var gitToken string
	var gitHash []byte
	var gitURL string
	if repository, parseErr := url.Parse(repositoryURL); parseErr == nil && (repository.Scheme == "http" || repository.Scheme == "https") {
		forgejoBase, baseErr := url.Parse(a.cfg.ForgejoURL)
		if baseErr != nil || repository.Scheme != forgejoBase.Scheme || repository.Host != forgejoBase.Host || repository.User != nil || repository.RawQuery != "" || repository.Fragment != "" || a.cfg.ForgejoAuthorization == "" || a.cfg.ForgejoCommitName == "" || a.cfg.ForgejoCommitEmail == "" {
			writeError(w, 409, "git_credential_unavailable")
			return
		}
		if _, parseErr = forgejo.RepositoryFromURL(repositoryURL); parseErr != nil {
			writeError(w, 409, "invalid_forgejo_repository")
			return
		}
		gitToken, gitHash, err = workerToken()
		if err != nil {
			writeError(w, 500, "token_error")
			return
		}
		gitURL = "pending"
	}
	var token int64
	if err = tx.QueryRow(r.Context(), `SELECT coalesce(max(fencing_token),0)+1 FROM attempts WHERE job_id=$1`, jobID).Scan(&token); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	attemptID, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	if gitURL != "" {
		gitURL = "http://" + listen + "/v1/git/" + attemptID + repositoryPath(repositoryURL)
	}
	snapshot := roleSnapshot{ID: roleID, Revision: roleRevision, RequiredCapabilities: required, AllowedPaths: allowed, ProtectedPaths: protectedPaths, ReadOnly: readOnly, Tools: tools, SecretRefs: secrets, Policies: agentpolicy.AgentPolicies{Work: workPolicy, Sandbox: sandboxPolicy}, Runtime: runtimeConfig}
	snapshotJSON, err := json.Marshal(snapshot)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	authorizations := taskPolicyInput.ProtectedPathAuthorizations
	if authorizations == nil {
		authorizations = []agentpolicy.ProtectedPathAuthorization{}
	}
	authorizationJSON, err := json.Marshal(authorizations)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	deadline := time.Now().UTC().Add(leaseDuration)
	if _, err = tx.Exec(r.Context(), `UPDATE jobs SET attempt_count=attempt_count+1,retry_not_before=NULL,updated_at=now() WHERE id=$1`, jobID); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO attempts(id,job_id,worker_id,fencing_token,state,baseline_commit,policy_revision,config_revision,model_id,model_slug,model_revision,mapping_revision,connection_revision,inference_token_hash,provider_id,git_token_hash,role_id,role_revision,capability_revision,project_policy_revision,role_snapshot,protected_path_authorizations) VALUES($1,$2,$3,$4,'running',$5,'bootstrap-v1','bootstrap-v1',$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`, attemptID, jobID, workerID, token, baseline, modelID, modelName, modelRevision, mappingRevision, connectionRevision, inferenceHash, providerID, gitHash, roleID, roleRevision, capabilityRevision, policyRevision, snapshotJSON, authorizationJSON)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO leases(job_id,attempt_id,fencing_token,expires_at) VALUES($1,$2,$3,$4)`, jobID, attemptID, token, deadline)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	_, err = tx.Exec(r.Context(), `UPDATE jobs SET execution_state='running',updated_at=now() WHERE id=$1`, jobID)
	if err != nil || tx.Commit(r.Context()) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{
		"jobId": jobID, "attemptId": attemptID, "fencingToken": token, "taskId": taskID, "taskRevision": revision,
		"baselineCommit": baseline, "repositoryUrl": repositoryURL, "gitURL": gitURL, "gitToken": gitToken,
		"gitCommitName": gitCommitName, "gitCommitEmail": gitCommitEmail, "definition": definition,
		"modelId": modelID, "providerId": providerID, "model": modelName, "modelRevision": modelRevision,
		"mappingRevision": mappingRevision, "capabilityRevision": capabilityRevision,
		"inferenceToken": inferenceToken, "inferenceURL": "http://" + listen + "/v1/inference/" + attemptID,
		"policyRevision": "bootstrap-v1", "projectPolicyRevision": policyRevision, "deadline": deadline,
		"roleId": roleID, "roleRevision": roleRevision, "allowedPaths": allowed, "protectedPaths": protectedPaths,
		"protectedPathAuthorizations": authorizations, "tools": tools, "secretRefs": secrets,
		"policies": snapshot.Policies, "runtime": runtimeConfig,
	})
}

func repositoryPath(raw string) string {
	u, _ := url.Parse(raw)
	return u.EscapedPath()
}

func (a *api) heartbeat(w http.ResponseWriter, r *http.Request) {
	var in leaseInput
	if readJSON(w, r, &in) != nil || in.FencingToken < 1 {
		writeError(w, 400, "invalid_heartbeat")
		return
	}
	deadline := time.Now().UTC().Add(leaseDuration)
	command, err := a.db.Exec(r.Context(), `UPDATE leases l SET expires_at=$3 FROM attempts a WHERE l.attempt_id=$1 AND l.fencing_token=$2 AND a.id=l.attempt_id AND a.worker_id=$4 AND a.state='running' AND l.expires_at>now()`, r.PathValue("id"), in.FencingToken, deadline, authenticatedWorkerID(r))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if command.RowsAffected() != 1 {
		writeError(w, 409, "stale_lease")
		return
	}
	writeJSON(w, 200, map[string]any{"deadline": deadline})
}

func changedFilesFromResult(result json.RawMessage) []string {
	var fields map[string]json.RawMessage
	if json.Unmarshal(result, &fields) != nil {
		return nil
	}
	paths := []string{}
	collect := func(raw json.RawMessage) {
		var values []string
		if json.Unmarshal(raw, &values) == nil {
			paths = append(paths, values...)
		}
	}
	for _, key := range []string{"changedFiles", "changedPaths"} {
		if raw, ok := fields[key]; ok {
			collect(raw)
		}
	}
	if captured, ok := fields["captured"]; ok {
		paths = append(paths, changedFilesFromResult(captured)...)
	}
	return paths
}

func workerViolationsFromResult(result json.RawMessage) []agentpolicy.Violation {
	var fields struct {
		Violations []agentpolicy.Violation `json:"protectedPathViolations"`
	}
	if json.Unmarshal(result, &fields) != nil {
		return nil
	}
	return fields.Violations
}

func (a *api) complete(w http.ResponseWriter, r *http.Request) {
	var in completeInput
	if readJSON(w, r, &in) != nil || in.FencingToken < 1 || !json.Valid(in.Result) {
		writeError(w, 400, "invalid_completion")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	var jobID, taskID, projectID, baseline, roleID string
	var taskRevision int64
	var snapshotRaw, authorizationRaw []byte
	err = tx.QueryRow(r.Context(), `SELECT l.job_id,j.task_id,j.task_revision,t.project_id,a.baseline_commit,coalesce(a.role_id,''),a.role_snapshot,a.protected_path_authorizations FROM leases l JOIN attempts a ON a.id=l.attempt_id JOIN jobs j ON j.id=l.job_id JOIN task_definitions t ON t.id=j.task_id AND t.revision=j.task_revision WHERE l.attempt_id=$1 AND l.fencing_token=$2 AND l.expires_at>now() AND a.state='running' AND a.worker_id=$3 FOR UPDATE OF l`, r.PathValue("id"), in.FencingToken, authenticatedWorkerID(r)).Scan(&jobID, &taskID, &taskRevision, &projectID, &baseline, &roleID, &snapshotRaw, &authorizationRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 409, "stale_lease")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	violations := []agentpolicy.Violation{}
	if len(snapshotRaw) > 0 && string(snapshotRaw) != "null" {
		var snapshot roleSnapshot
		if json.Unmarshal(snapshotRaw, &snapshot) == nil {
			authorizations := []agentpolicy.ProtectedPathAuthorization{}
			if len(authorizationRaw) > 0 && string(authorizationRaw) != "null" {
				_ = json.Unmarshal(authorizationRaw, &authorizations)
			}
			violations = append(violations, agentpolicy.EvaluatePaths(changedFilesFromResult(in.Result), snapshot.AllowedPaths, snapshot.ProtectedPaths, authorizations, baseline)...)
		}
	}
	violations = append(violations, workerViolationsFromResult(in.Result)...)
	issueIDs := []string{}
	if len(violations) > 0 {
		seen := map[string]bool{}
		for _, violation := range violations {
			key := "guard:" + r.PathValue("id") + ":" + violation.Reason + ":" + violation.Path
			if seen[key] {
				continue
			}
			seen[key] = true
			kind := "spec"
			capability := "protected-path"
			if violation.Reason == "outside_allowed_scope" {
				kind = "task"
				capability = "write-scope"
			}
			issueID, issueErr := recordIssue(r.Context(), tx, issueRecord{
				IssueKey: key, Kind: kind, Severity: "error", ProjectID: projectID, TaskID: taskID, TaskRevision: taskRevision, JobID: jobID, AttemptID: r.PathValue("id"), Capability: capability,
				Evidence: map[string]any{"reason": violation.Reason, "path": violation.Path, "changedFiles": changedFilesFromResult(in.Result), "baselineCommit": baseline, "roleId": roleID},
			})
			if issueErr != nil {
				writeError(w, 500, "storage_error")
				return
			}
			issueIDs = append(issueIDs, issueID)
		}
	}
	var outcome struct {
		PermanentFailure bool   `json:"permanentFailure"`
		Retryable        *bool  `json:"retryable"`
		FailureKind      string `json:"failureKind"`
		Error            string `json:"error"`
		LastError        string `json:"lastError"`
	}
	_ = json.Unmarshal(in.Result, &outcome)
	permanentFailure := outcome.PermanentFailure || (outcome.Retryable != nil && !*outcome.Retryable)
	transient := !permanentFailure && len(violations) == 0 && in.ExitStatus != 0 && outcome.Retryable != nil && *outcome.Retryable
	state := "implemented"
	attemptState := "completed"
	if in.ExitStatus != 0 || len(violations) > 0 || permanentFailure || transient {
		state = "failed"
		attemptState = "failed"
	}
	var attemptCount int
	if err = tx.QueryRow(r.Context(), `SELECT attempt_count FROM jobs WHERE id=$1`, jobID).Scan(&attemptCount); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	policy, err := loadSchedulingPolicy(r.Context(), tx, projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	retryScheduled := false
	retryExhausted := false
	retryBackoff := 0
	var retryAfter time.Time
	if transient {
		if attemptCount <= policy.MaxRetries {
			retryScheduled = true
			backoff := policy.RetryBackoffSeconds
			for i := 1; i < attemptCount; i++ {
				if backoff >= 1800 {
					backoff = 3600
					break
				}
				backoff *= 2
			}
			if backoff > 3600 {
				backoff = 3600
			}
			retryBackoff = backoff
			retryAfter = time.Now().UTC().Add(time.Duration(backoff) * time.Second)
		} else {
			retryExhausted = true
			permanentFailure = true
			outcome.PermanentFailure = true
		}
	}
	_, err = tx.Exec(r.Context(), `UPDATE attempts SET state=$2,result=$3,finished_at=now() WHERE id=$1`, r.PathValue("id"), attemptState, in.Result)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	_, err = tx.Exec(r.Context(), `DELETE FROM leases WHERE attempt_id=$1`, r.PathValue("id"))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	jobState := state
	jobIntegrationBlocked := state == "failed"
	if retryScheduled {
		jobState = "ready"
		jobIntegrationBlocked = false
	}
	_, err = tx.Exec(r.Context(), `UPDATE jobs SET execution_state=$2,integration_state=CASE WHEN $3 THEN 'blocked' ELSE integration_state END,retry_not_before=CASE WHEN $4 THEN now() + make_interval(secs => $5) ELSE NULL END,updated_at=now() WHERE id=$1`, jobID, jobState, jobIntegrationBlocked, retryScheduled, retryBackoff)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var queueID, queueChangeID, queueTaskID, queueRevision string
	err = tx.QueryRow(r.Context(), `SELECT id,change_id,task_id,source_revision FROM delivery_queue WHERE job_id=$1 FOR UPDATE`, jobID).Scan(&queueID, &queueChangeID, &queueTaskID, &queueRevision)
	var recordedBlocker *changequeue.Blocker
	if err == nil {
		if retryScheduled {
			if _, err := tx.Exec(r.Context(), `UPDATE delivery_queue SET state='queued',reason='retry scheduled after transient failure',updated_at=now() WHERE id=$1`, queueID); err != nil {
				writeError(w, 500, "storage_error")
				return
			}
		} else if state == "failed" {
			kind := changequeue.BlockerValidationFailed
			reason := "attempt validation failed"
			if len(violations) > 0 {
				kind = changequeue.BlockerPolicyDenied
				reason = "policy denied protected path or write scope change"
			} else if retryExhausted {
				kind = "permanent-failure"
				reason = fmt.Sprintf("retry limit reached after %d attempts", attemptCount)
				if outcome.LastError != "" {
					reason += ": " + outcome.LastError
				} else if outcome.Error != "" {
					reason += ": " + outcome.Error
				}
			} else if permanentFailure {
				reason = "permanent non-retryable failure"
				if outcome.Error != "" {
					reason = "permanent non-retryable failure: " + outcome.Error
				} else if outcome.LastError != "" {
					reason = "permanent non-retryable failure: " + outcome.LastError
				}
			}
			blocker := changequeue.Blocker{Kind: kind, ChangeID: queueChangeID, TaskID: queueTaskID, Reason: reason}
			if err := openQueueBlocker(r.Context(), tx, projectID, queueRevision, blocker); err != nil {
				writeError(w, 500, "storage_error")
				return
			}
			recordedBlocker = &blocker
			if _, err := tx.Exec(r.Context(), `UPDATE delivery_queue SET state='stopped',reason=$2,updated_at=now() WHERE id=$1`, queueID, kind+": "+reason); err != nil {
				writeError(w, 500, "storage_error")
				return
			}
		} else {
			if _, err := tx.Exec(r.Context(), `UPDATE delivery_queue SET state='awaiting_review',reason='awaiting publication',updated_at=now() WHERE id=$1`, queueID); err != nil {
				writeError(w, 500, "storage_error")
				return
			}
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 500, "storage_error")
		return
	}
	if tx.Commit(r.Context()) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	responseState := state
	if retryScheduled {
		responseState = "ready"
	}
	response := map[string]any{"jobId": jobID, "executionState": responseState}
	if retryScheduled {
		response["retryScheduled"] = true
		response["retryAfter"] = retryAfter
		response["attemptCount"] = attemptCount
		a.emitFeedback(r.Context(), "attempt.retry", map[string]any{"projectId": projectID, "jobId": jobID, "attemptId": r.PathValue("id"), "attemptCount": attemptCount, "retryAfter": retryAfter})
	}
	if permanentFailure {
		response["permanentFailure"] = true
		response["retryable"] = false
		if outcome.FailureKind != "" {
			response["failureKind"] = outcome.FailureKind
		}
	}
	if recordedBlocker != nil {
		response["blockerId"] = blockerID(projectID, recordedBlocker.Key())
		a.emitFeedback(r.Context(), "blocker.created", map[string]any{"projectId": projectID, "changeId": recordedBlocker.ChangeID, "taskId": recordedBlocker.TaskID, "kind": recordedBlocker.Kind, "reason": recordedBlocker.Reason})
	}
	if len(issueIDs) > 0 {
		response["issueIds"] = issueIDs
	}
	writeJSON(w, 200, response)
}
