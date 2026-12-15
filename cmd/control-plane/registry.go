package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/spanditime/agent-platform/internal/domain/agentpolicy"
)

var identifier = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
var commitID = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

type projectInput struct {
	ID             string                     `json:"id"`
	RepositoryURL  string                     `json:"repositoryUrl"`
	CredentialRef  string                     `json:"credentialRef"`
	StableBranch   string                     `json:"stableBranch"`
	SourceRevision string                     `json:"sourceRevision"`
	AgentPolicy    json.RawMessage            `json:"agentPolicy,omitempty"`
	Roles          map[string]json.RawMessage `json:"roles,omitempty"`
}
type taskInput struct {
	ID           string          `json:"id"`
	Revision     int64           `json:"revision"`
	SourceCommit string          `json:"sourceCommit"`
	Bootstrap    bool            `json:"bootstrap"`
	Definition   json.RawMessage `json:"definition"`
}
type approvalInput struct {
	JobID          string          `json:"jobId"`
	ReviewedCommit string          `json:"reviewedCommit"`
	ActorRef       string          `json:"actorRef"`
	Source         string          `json:"source"`
	Evidence       json.RawMessage `json:"evidence"`
}

func randomID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
func conflict(err error) bool { var p *pgconn.PgError; return errors.As(err, &p) && p.Code == "23505" }

func (a *api) createProject(w http.ResponseWriter, r *http.Request) {
	var in projectInput
	if readJSON(w, r, &in) != nil || !identifier.MatchString(in.ID) || in.RepositoryURL == "" || in.CredentialRef == "" || in.StableBranch == "" || !commitID.MatchString(in.SourceRevision) {
		writeError(w, 400, "invalid_project")
		return
	}
	roles, policy, parseErr := parseProjectAgentInput(in)
	if parseErr != nil {
		writeValidationError(w, parseErr)
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `INSERT INTO projects(id,repository_url,credential_ref,stable_branch,source_revision) VALUES($1,$2,$3,$4,$5)`, in.ID, in.RepositoryURL, in.CredentialRef, in.StableBranch, in.SourceRevision)
	if conflict(err) {
		writeError(w, 409, "project_exists")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = storeProjectPolicy(r.Context(), tx, in.ID, roles, policy); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	in.AgentPolicy = nil
	in.Roles = nil
	writeJSON(w, 201, in)
}
func (a *api) listProjects(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT id,repository_url,credential_ref,stable_branch,source_revision FROM projects ORDER BY id`)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []projectInput{}
	for rows.Next() {
		var p projectInput
		if rows.Scan(&p.ID, &p.RepositoryURL, &p.CredentialRef, &p.StableBranch, &p.SourceRevision) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, p)
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, items)
}
func (a *api) getProject(w http.ResponseWriter, r *http.Request) {
	var p projectInput
	err := a.db.QueryRow(r.Context(), `SELECT id,repository_url,credential_ref,stable_branch,source_revision FROM projects WHERE id=$1`, r.PathValue("id")).Scan(&p.ID, &p.RepositoryURL, &p.CredentialRef, &p.StableBranch, &p.SourceRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "project_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, p)
}
func (a *api) createTask(w http.ResponseWriter, r *http.Request) {
	var in taskInput
	if readJSON(w, r, &in) != nil || !in.Bootstrap || !identifier.MatchString(in.ID) || in.Revision < 1 || !commitID.MatchString(in.SourceCommit) || !json.Valid(in.Definition) {
		writeError(w, 400, "invalid_bootstrap_task")
		return
	}
	var definition struct {
		ID        string `json:"id"`
		Revision  int64  `json:"revision"`
		ProjectID string `json:"projectId"`
	}
	if json.Unmarshal(in.Definition, &definition) != nil || definition.ID != in.ID || definition.Revision != in.Revision || definition.ProjectID != r.PathValue("id") {
		writeError(w, 400, "definition_mismatch")
		return
	}
	if _, ok := taskWorkload(in.Definition); !ok {
		writeError(w, 400, "invalid_workload_kind")
		return
	}
	policyInput, policyErr := parseTaskPolicyInput(in.Definition)
	if policyErr != nil {
		writeValidationError(w, policyErr)
		return
	}
	for _, auth := range policyInput.ProtectedPathAuthorizations {
		if auth.BaseRevision != in.SourceCommit {
			writeValidationError(w, &agentpolicy.ValidationError{Code: "invalid_protected_authorization", Detail: "protected path authorization baseRevision must equal the task sourceCommit"})
			return
		}
	}
	jobID, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `INSERT INTO task_definitions(id,revision,project_id,source_commit,definition,approved_at) VALUES($1,$2,$3,$4,$5,$6)`, in.ID, in.Revision, r.PathValue("id"), in.SourceCommit, in.Definition, time.Now().UTC())
	if conflict(err) {
		writeError(w, 409, "task_revision_exists")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO jobs(id,task_id,task_revision,execution_state,integration_state) VALUES($1,$2,$3,'ready','blocked')`, jobID, in.ID, in.Revision)
	if err != nil || tx.Commit(r.Context()) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 201, map[string]any{"jobId": jobID, "taskId": in.ID, "revision": in.Revision, "sourceCommit": in.SourceCommit})
}
func (a *api) getTask(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT t.id,t.revision,t.project_id,t.source_commit,t.definition,j.id,j.execution_state,j.integration_state FROM task_definitions t JOIN jobs j ON j.task_id=t.id AND j.task_revision=t.revision WHERE t.id=$1 ORDER BY t.revision`, r.PathValue("id"))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, project, source, job, execution, integration string
		var revision int64
		var definition json.RawMessage
		if rows.Scan(&id, &revision, &project, &source, &definition, &job, &execution, &integration) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		issues, issueErr := a.issuesForTask(r, id, revision)
		if issueErr != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"id": id, "revision": revision, "projectId": project, "sourceCommit": source, "definition": definition, "jobId": job, "executionState": execution, "integrationState": integration, "issues": issues})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if len(items) == 0 {
		writeError(w, 404, "task_not_found")
		return
	}
	writeJSON(w, 200, items)
}
func (a *api) createApproval(w http.ResponseWriter, r *http.Request) {
	var in approvalInput
	if readJSON(w, r, &in) != nil || in.JobID == "" || !commitID.MatchString(in.ReviewedCommit) || in.ActorRef == "" || in.Source != "api-human" || !json.Valid(in.Evidence) {
		writeError(w, 400, "invalid_approval")
		return
	}
	id, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	_, err = a.db.Exec(r.Context(), `INSERT INTO approvals(id,job_id,reviewed_commit,actor_ref,source,observed_at,evidence) VALUES($1,$2,$3,$4,$5,now(),$6)`, id, in.JobID, in.ReviewedCommit, in.ActorRef, in.Source, in.Evidence)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 201, map[string]any{"id": id, "jobId": in.JobID, "reviewedCommit": in.ReviewedCommit})
}

func (a *api) listApprovals(w http.ResponseWriter, r *http.Request) {
	jobID := r.URL.Query().Get("jobId")
	if jobID == "" {
		writeError(w, 400, "job_id_required")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id,job_id,reviewed_commit,actor_ref,source,observed_at,evidence FROM approvals WHERE job_id=$1 ORDER BY observed_at,id`, jobID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, job, commit, actor, source string
		var observed time.Time
		var evidence json.RawMessage
		if rows.Scan(&id, &job, &commit, &actor, &source, &observed, &evidence) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"id": id, "jobId": job, "reviewedCommit": commit, "actorRef": actor, "source": source, "observedAt": observed, "evidence": evidence})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, items)
}
