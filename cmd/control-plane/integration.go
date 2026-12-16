package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/spanditime/agent-platform/internal/adapters/forgejo"
)

type publicationInput struct {
	Branch     string `json:"branch"`
	HeadCommit string `json:"headCommit"`
	Title      string `json:"title"`
}

func (a *api) forgejo() (*forgejo.Adapter, error) {
	return forgejo.New(a.cfg.ForgejoURL, a.cfg.ForgejoAuthorization)
}
func (a *api) getJob(w http.ResponseWriter, r *http.Request) {
	var id, task, execution, integration string
	var revision int64
	var pullRequestNumber *int64
	err := a.db.QueryRow(r.Context(), `SELECT j.id,j.task_id,j.task_revision,j.execution_state,j.integration_state,l.pull_request_number FROM jobs j LEFT JOIN pull_request_links l ON l.job_id=j.id WHERE j.id=$1`, r.PathValue("id")).Scan(&id, &task, &revision, &execution, &integration, &pullRequestNumber)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "job_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	response := map[string]any{"id": id, "taskId": task, "taskRevision": revision, "executionState": execution, "integrationState": integration}
	issues, issueErr := a.issuesForJob(r, id)
	if issueErr != nil {
		writeError(w, 500, "storage_error")
		return
	}
	response["issues"] = issues
	if pullRequestNumber != nil {
		response["pullRequestNumber"] = *pullRequestNumber
	}
	writeJSON(w, 200, response)
}
func (a *api) publish(w http.ResponseWriter, r *http.Request) {
	lockConn, err := a.db.Acquire(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer lockConn.Release()
	if _, err = lockConn.Exec(r.Context(), `SELECT pg_advisory_lock(hashtext($1))`, r.PathValue("id")); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = lockConn.Exec(unlockCtx, `SELECT pg_advisory_unlock(hashtext($1))`, r.PathValue("id"))
	}()
	var in publicationInput
	if readJSON(w, r, &in) != nil || in.Branch == "" || !commitID.MatchString(in.HeadCommit) || strings.TrimSpace(in.Title) == "" {
		writeError(w, 400, "invalid_publication")
		return
	}
	provider, err := a.forgejo()
	if err != nil {
		writeError(w, 503, "forgejo_unavailable")
		return
	}
	var repoURL, base, execution, recordedHead string
	err = a.db.QueryRow(r.Context(), `SELECT p.repository_url,p.stable_branch,j.execution_state,a.result->>'headCommit' FROM jobs j JOIN task_definitions t ON t.id=j.task_id AND t.revision=j.task_revision JOIN projects p ON p.id=t.project_id JOIN attempts a ON a.job_id=j.id AND a.state='completed' WHERE j.id=$1 ORDER BY a.started_at DESC LIMIT 1`, r.PathValue("id")).Scan(&repoURL, &base, &execution, &recordedHead)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 409, "job_not_implemented")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if execution != "implemented" || recordedHead != in.HeadCommit {
		writeError(w, 409, "head_mismatch")
		return
	}
	repo, err := forgejo.RepositoryFromURL(repoURL)
	if err != nil {
		writeError(w, 400, "invalid_forgejo_repository")
		return
	}
	if !a.protectionVerified(r.Context(), provider, repo, base) {
		writeError(w, 409, "forgejo_protection_unverified")
		return
	}
	var existing int64
	err = a.db.QueryRow(r.Context(), `SELECT pull_request_number FROM pull_request_links WHERE job_id=$1`, r.PathValue("id")).Scan(&existing)
	if err == nil {
		writeJSON(w, 200, map[string]any{"pullRequestNumber": existing})
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 500, "storage_error")
		return
	}
	pull, found, err := provider.FindByHead(r.Context(), repo, in.Branch, in.HeadCommit)
	if err != nil {
		writeError(w, 502, "forgejo_publication_reconciliation_failed")
		return
	}
	created := false
	if !found {
		pull, err = provider.CreateDraft(r.Context(), repo, base, in.Branch, in.Title)
		if err != nil {
			pull, found, _ = provider.FindByHead(r.Context(), repo, in.Branch, in.HeadCommit)
			if !found {
				writeError(w, 502, "forgejo_publication_failed")
				return
			}
		} else {
			created = true
		}
	}
	if pull.Number < 1 || pull.Head.SHA != in.HeadCommit || (created && !pull.Draft) {
		writeError(w, 409, "published_head_or_draft_mismatch")
		return
	}
	_, err = a.db.Exec(r.Context(), `INSERT INTO pull_request_links(job_id,forgejo_repository,pull_request_number,head_commit) VALUES($1,$2,$3,$4) ON CONFLICT(job_id) DO NOTHING`, r.PathValue("id"), repo, pull.Number, in.HeadCommit)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	_, err = a.db.Exec(r.Context(), `UPDATE jobs SET integration_state='draft',updated_at=now() WHERE id=$1`, r.PathValue("id"))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	_, err = a.db.Exec(r.Context(), `UPDATE delivery_queue SET state='awaiting_review',reason='awaiting independent CI and human approval',pull_request_number=$2,updated_at=now() WHERE job_id=$1`, r.PathValue("id"), pull.Number)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	status := 200
	if created {
		status = 201
	}
	writeJSON(w, status, map[string]any{"pullRequestNumber": pull.Number, "headCommit": in.HeadCommit})
}
func (a *api) reconcile(w http.ResponseWriter, r *http.Request) {
	provider, err := a.forgejo()
	if err != nil {
		writeError(w, 503, "forgejo_unavailable")
		return
	}
	obs, err := a.observeJob(r.Context(), r.PathValue("id"), provider)
	if err != nil {
		var apiErr *observedAPIError
		if errors.As(err, &apiErr) {
			writeError(w, apiErr.Status, apiErr.Code)
			return
		}
		writeError(w, 500, "storage_error")
		return
	}
	if err := a.recordReconcile(r.Context(), obs); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	response := map[string]any{"integrationState": obs.State, "headCommit": obs.Pull.Head.SHA, "independentCI": obs.IndependentCI, "reviewApproved": obs.ReviewApproved, "apiApproval": obs.ApprovalHead == obs.Pull.Head.SHA, "merged": obs.Pull.Merged}
	if obs.State == "merged" {
		continuation, continuationErr := a.continueAfterMerge(r.Context(), obs.ProjectID)
		if continuationErr != nil {
			response["continuationError"] = "stable_branch_rescan_failed"
		} else {
			response["continuation"] = continuation
		}
	}
	writeJSON(w, 200, response)
}

func (a *api) protectionVerified(ctx context.Context, provider *forgejo.Adapter, repo, branch string) bool {
	if a.cfg.ForgejoCIContext == "" {
		return false
	}
	protection, err := provider.Protection(ctx, repo, branch)
	if err != nil || !protection.ApplyToAdmins || !protection.EnableStatusCheck || protection.RequiredApprovals < 1 {
		return false
	}
	for _, context := range protection.StatusCheckContexts {
		if context == a.cfg.ForgejoCIContext {
			return true
		}
	}
	return false
}
