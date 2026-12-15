package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/spanditime/agent-platform/internal/domain/agentpolicy"
)

type dbExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func decodeEmbeddedDocument(raw json.RawMessage) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, errors.New("empty document")
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return nil, err
		}
		if strings.TrimSpace(text) == "" {
			return nil, errors.New("empty document")
		}
		return []byte(text), nil
	}
	return trimmed, nil
}

func parseProjectAgentInput(in projectInput) (map[string]agentpolicy.Role, *agentpolicy.Policy, error) {
	hasPolicy := len(bytes.TrimSpace(in.AgentPolicy)) > 0 && !bytes.Equal(bytes.TrimSpace(in.AgentPolicy), []byte("null"))
	hasRoles := len(in.Roles) > 0
	if !hasPolicy && !hasRoles {
		return nil, nil, nil
	}
	if !hasPolicy || !hasRoles {
		return nil, nil, &agentpolicy.ValidationError{Code: "invalid_agent_policy", Detail: "roles and agentPolicy must be supplied together"}
	}
	roles := map[string]agentpolicy.Role{}
	for id, raw := range in.Roles {
		if !identifier.MatchString(id) {
			return nil, nil, &agentpolicy.ValidationError{Code: "invalid_role", Detail: "invalid role identifier " + id}
		}
		document, err := decodeEmbeddedDocument(raw)
		if err != nil {
			return nil, nil, &agentpolicy.ValidationError{Code: "invalid_role", Detail: "role " + id + ": " + err.Error()}
		}
		role, err := agentpolicy.ParseRole(id, document)
		if err != nil {
			return nil, nil, err
		}
		roles[id] = role
	}
	policyDocument, err := decodeEmbeddedDocument(in.AgentPolicy)
	if err != nil {
		return nil, nil, &agentpolicy.ValidationError{Code: "invalid_agent_policy", Detail: err.Error()}
	}
	policy, err := agentpolicy.ParsePolicy(policyDocument, roles)
	if err != nil {
		return nil, nil, err
	}
	return roles, &policy, nil
}

func writeValidationError(w http.ResponseWriter, err error) {
	code := agentpolicy.ErrorCode(err)
	detail := agentpolicy.ErrorDetail(err)
	if code == "" {
		code, detail = "invalid_agent_policy", err.Error()
	}
	writeJSON(w, http.StatusBadRequest, map[string]any{"error": code, "detail": detail})
}

func storeProjectPolicy(ctx context.Context, tx pgx.Tx, projectID string, roles map[string]agentpolicy.Role, policy *agentpolicy.Policy) error {
	if policy == nil {
		return nil
	}
	runtimeJSON, err := json.Marshal(policy.Runtime)
	if err != nil {
		return err
	}
	workloads, err := json.Marshal(policy.WorkloadRoles)
	if err != nil {
		return err
	}
	protected, err := json.Marshal(policy.ProtectedPaths)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO project_agent_policies(project_id,version,runtime,isolation_profile,workload_roles,protected_paths,revision,updated_at) VALUES($1,$2,$3,$4,$5,$6,1,now()) ON CONFLICT(project_id) DO UPDATE SET version=EXCLUDED.version,runtime=EXCLUDED.runtime,isolation_profile=EXCLUDED.isolation_profile,workload_roles=EXCLUDED.workload_roles,protected_paths=EXCLUDED.protected_paths,revision=project_agent_policies.revision+1,updated_at=now()`, projectID, policy.Version, runtimeJSON, policy.Runtime.IsolationProfile, workloads, protected); err != nil {
		return err
	}
	roleIDs := make([]string, 0, len(roles))
	for id := range roles {
		roleIDs = append(roleIDs, id)
	}
	sort.Strings(roleIDs)
	for _, roleID := range roleIDs {
		role := roles[roleID]
		policyAgent, hasAgent := policy.Agents[roleID]
		required := role.RequiredCapabilities
		allowed := role.AllowedPaths
		protectedPaths := role.ProtectedPaths
		readOnly := role.ReadOnly
		tools := []string{}
		secrets := []string{}
		workPolicy, sandboxPolicy := "unset", "unset"
		if hasAgent {
			required = policyAgent.RequiredModel
			allowed = policyAgent.AllowedPaths
			protectedPaths = policyAgent.ProtectedPaths
			readOnly = policyAgent.ReadOnly
			tools = policyAgent.Tools
			secrets = policyAgent.SecretRefs
			workPolicy = policyAgent.Policies.Work
			sandboxPolicy = policyAgent.Policies.Sandbox
		}
		requiredJSON, _ := json.Marshal(required)
		allowedJSON, _ := json.Marshal(allowed)
		protectedJSON, _ := json.Marshal(protectedPaths)
		toolsJSON, _ := json.Marshal(tools)
		secretsJSON, _ := json.Marshal(secrets)
		if _, err = tx.Exec(ctx, `INSERT INTO project_roles(project_id,role_id,required_capabilities,allowed_paths,protected_paths,read_only,tools,secret_refs,work_policy,sandbox_policy,revision,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,1,now()) ON CONFLICT(project_id,role_id) DO UPDATE SET required_capabilities=EXCLUDED.required_capabilities,allowed_paths=EXCLUDED.allowed_paths,protected_paths=EXCLUDED.protected_paths,read_only=EXCLUDED.read_only,tools=EXCLUDED.tools,secret_refs=EXCLUDED.secret_refs,work_policy=EXCLUDED.work_policy,sandbox_policy=EXCLUDED.sandbox_policy,revision=project_roles.revision+1,updated_at=now()`, projectID, roleID, requiredJSON, allowedJSON, protectedJSON, readOnly, toolsJSON, secretsJSON, workPolicy, sandboxPolicy); err != nil {
			return err
		}
	}
	return nil
}

type taskPolicyInput struct {
	Role                        string                                   `json:"role"`
	ProtectedPathAuthorizations []agentpolicy.ProtectedPathAuthorization `json:"protectedPathAuthorizations"`
}

func parseTaskPolicyInput(definition json.RawMessage) (taskPolicyInput, error) {
	var in taskPolicyInput
	if err := json.Unmarshal(definition, &in); err != nil {
		return taskPolicyInput{}, &agentpolicy.ValidationError{Code: "invalid_task_policy", Detail: "task policy fields are malformed"}
	}
	if in.Role != "" && !identifier.MatchString(in.Role) {
		return taskPolicyInput{}, &agentpolicy.ValidationError{Code: "invalid_role", Detail: "task role identifier is invalid"}
	}
	normalized := make([]agentpolicy.ProtectedPathAuthorization, 0, len(in.ProtectedPathAuthorizations))
	for _, raw := range in.ProtectedPathAuthorizations {
		auth, err := agentpolicy.NormalizeAuthorization(raw)
		if err != nil {
			return taskPolicyInput{}, err
		}
		normalized = append(normalized, auth)
	}
	in.ProtectedPathAuthorizations = normalized
	return in, nil
}

type issueRecord struct {
	ID                string
	IssueKey          string
	Kind              string
	Severity          string
	ProjectID         string
	TaskID            string
	TaskRevision      int64
	JobID             string
	AttemptID         string
	Capability        string
	Evidence          any
	Status            string
	Resolution        *string
	ResolvedBy        *string
	ResolvedAt        *time.Time
	ResultingRevision *string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func issueIDFor(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}

func recordIssue(ctx context.Context, db dbExecutor, issue issueRecord) (string, error) {
	if issue.ID == "" {
		issue.ID = issueIDFor(issue.IssueKey)
	}
	if issue.Kind == "" {
		issue.Kind = "task"
	}
	if issue.Severity == "" {
		issue.Severity = "error"
	}
	evidence := []byte(`{}`)
	if issue.Evidence != nil {
		data, err := json.Marshal(issue.Evidence)
		if err != nil {
			return "", err
		}
		evidence = data
	}
	var id string
	err := db.QueryRow(ctx, `INSERT INTO issues(id,issue_key,kind,severity,project_id,task_id,task_revision,job_id,attempt_id,capability,evidence,status) VALUES($1,$2,$3,$4,nullif($5,''),nullif($6,''),nullif($7,0),nullif($8,''),nullif($9,''),nullif($10,''),$11,'open') ON CONFLICT(issue_key) DO UPDATE SET evidence=EXCLUDED.evidence,status='open',resolution=NULL,resolved_by=NULL,resolved_at=NULL,resulting_revision=NULL,updated_at=now() RETURNING id`, issue.ID, issue.IssueKey, issue.Kind, issue.Severity, issue.ProjectID, issue.TaskID, issue.TaskRevision, issue.JobID, issue.AttemptID, issue.Capability, evidence).Scan(&id)
	return id, err
}

func issueMap(issue issueRecord) map[string]any {
	return map[string]any{
		"id": issue.ID, "issueKey": issue.IssueKey, "kind": issue.Kind, "severity": issue.Severity,
		"projectId": issue.ProjectID, "taskId": issue.TaskID, "taskRevision": issue.TaskRevision,
		"jobId": issue.JobID, "attemptId": issue.AttemptID, "capability": issue.Capability,
		"evidence": issue.Evidence, "status": issue.Status, "resolution": issue.Resolution,
		"resolvedBy": issue.ResolvedBy, "resolvedAt": issue.ResolvedAt, "resultingRevision": issue.ResultingRevision,
		"createdAt": issue.CreatedAt, "updatedAt": issue.UpdatedAt,
	}
}
