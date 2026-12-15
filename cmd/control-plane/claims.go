package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/spanditime/agent-platform/internal/adapters/forgejo"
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
	var jobID, taskID, baseline, repositoryURL string
	var definition json.RawMessage
	var revision int64
	err = tx.QueryRow(r.Context(), `SELECT j.id,j.task_id,j.task_revision,t.source_commit,p.repository_url,t.definition FROM jobs j JOIN task_definitions t ON t.id=j.task_id AND t.revision=j.task_revision JOIN projects p ON p.id=t.project_id WHERE j.execution_state='ready' AND NOT EXISTS (SELECT 1 FROM leases l WHERE l.job_id=j.id) ORDER BY j.created_at,j.id FOR UPDATE OF j SKIP LOCKED LIMIT 1`).Scan(&jobID, &taskID, &revision, &baseline, &repositoryURL, &definition)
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
	var modelID, modelName, providerID string
	var mappingRevision, modelRevision int64
	err = tx.QueryRow(r.Context(), `SELECT m.model_id,m.revision,c.model_slug,c.revision,c.provider_id FROM project_model_mappings m JOIN model_catalog c ON c.id=m.model_id AND c.enabled=true JOIN task_definitions t ON t.project_id=m.project_id WHERE t.id=$1 AND t.revision=$2 AND m.workload_kind=$3`, taskID, revision, kind).Scan(&modelID, &mappingRevision, &modelName, &modelRevision, &providerID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 409, "model_mapping_unavailable")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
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
	deadline := time.Now().UTC().Add(leaseDuration)
	_, err = tx.Exec(r.Context(), `INSERT INTO attempts(id,job_id,worker_id,fencing_token,state,baseline_commit,policy_revision,config_revision,model_id,model_slug,model_revision,mapping_revision,connection_revision,inference_token_hash,provider_id,git_token_hash) VALUES($1,$2,$3,$4,'running',$5,'bootstrap-v1','bootstrap-v1',$6,$7,$8,$9,$10,$11,$12,$13)`, attemptID, jobID, workerID, token, baseline, modelID, modelName, modelRevision, mappingRevision, connectionRevision, inferenceHash, providerID, gitHash)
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
	writeJSON(w, 200, map[string]any{"jobId": jobID, "attemptId": attemptID, "fencingToken": token, "taskId": taskID, "taskRevision": revision, "baselineCommit": baseline, "repositoryUrl": repositoryURL, "gitURL": gitURL, "gitToken": gitToken, "gitCommitName": gitCommitName, "gitCommitEmail": gitCommitEmail, "definition": definition, "modelId": modelID, "providerId": providerID, "model": modelName, "inferenceToken": inferenceToken, "inferenceURL": "http://" + listen + "/v1/inference/" + attemptID, "policyRevision": "bootstrap-v1", "deadline": deadline})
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
	var jobID string
	err = tx.QueryRow(r.Context(), `SELECT l.job_id FROM leases l JOIN attempts a ON a.id=l.attempt_id WHERE l.attempt_id=$1 AND l.fencing_token=$2 AND l.expires_at>now() AND a.state='running' AND a.worker_id=$3 FOR UPDATE OF l`, r.PathValue("id"), in.FencingToken, authenticatedWorkerID(r)).Scan(&jobID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 409, "stale_lease")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	state := "implemented"
	attemptState := "completed"
	if in.ExitStatus != 0 {
		state = "failed"
		attemptState = "failed"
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
	_, err = tx.Exec(r.Context(), `UPDATE jobs SET execution_state=$2,updated_at=now() WHERE id=$1`, jobID, state)
	if err != nil || tx.Commit(r.Context()) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, map[string]any{"jobId": jobID, "executionState": state})
}
