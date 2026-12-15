package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/spanditime/agent-platform/internal/adapters/forgejo"
	gate "github.com/spanditime/agent-platform/internal/domain/integration"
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
	if !a.protectionVerified(r, provider, repo, base) {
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
	var repo, expectedHead, stableBranch string
	var number int64
	err = a.db.QueryRow(r.Context(), `SELECT forgejo_repository,pull_request_number,head_commit FROM pull_request_links WHERE job_id=$1`, r.PathValue("id")).Scan(&repo, &number, &expectedHead)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "publication_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	err = a.db.QueryRow(r.Context(), `SELECT p.stable_branch FROM jobs j JOIN task_definitions t ON t.id=j.task_id AND t.revision=j.task_revision JOIN projects p ON p.id=t.project_id WHERE j.id=$1`, r.PathValue("id")).Scan(&stableBranch)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !a.protectionVerified(r, provider, repo, stableBranch) {
		writeError(w, 409, "forgejo_protection_unverified")
		return
	}
	pull, err := provider.Pull(r.Context(), repo, number)
	if err != nil {
		writeError(w, 502, "forgejo_observation_failed")
		return
	}
	reviews, err := provider.Reviews(r.Context(), repo, number)
	if err != nil {
		writeError(w, 502, "forgejo_review_observation_failed")
		return
	}
	statuses, err := provider.Statuses(r.Context(), repo, pull.Head.SHA)
	if err != nil {
		writeError(w, 502, "forgejo_status_observation_failed")
		return
	}
	approved := false
	for _, review := range reviews {
		if strings.EqualFold(review.State, "APPROVED") && review.CommitID == pull.Head.SHA {
			approved = true
			break
		}
	}
	ci := false
	var latest *forgejo.Status
	for _, status := range statuses {
		if status.Context == a.cfg.ForgejoCIContext && a.cfg.ForgejoCIContext != "" && (latest == nil || status.ID > latest.ID) {
			copy := status
			latest = &copy
		}
	}
	if latest != nil && latest.State == "success" {
		if a.cfg.ForgejoCIActor != "" {
			ci = latest.Creator != nil && latest.Creator.Login == a.cfg.ForgejoCIActor
		} else {
			ci = latest.Creator == nil && strings.HasPrefix(latest.TargetURL, "/"+repo+"/actions/runs/")
		}
	}
	var approvalHead string
	err = a.db.QueryRow(r.Context(), `SELECT reviewed_commit FROM approvals WHERE job_id=$1 AND reviewed_commit=$2 ORDER BY observed_at DESC LIMIT 1`, r.PathValue("id"), pull.Head.SHA).Scan(&approvalHead)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 500, "storage_error")
		return
	}
	state := gate.Evaluate(gate.Observation{ExpectedHead: expectedHead, ActualHead: pull.Head.SHA, ApprovedHead: approvalHead, ReviewApproved: approved, IndependentCIPassed: ci, Merged: pull.Merged, MergedCommit: pull.MergeCommitSHA})
	evidence, _ := json.Marshal(map[string]any{"repository": repo, "pullRequestNumber": number, "head": pull.Head.SHA, "statuses": statuses, "reviews": reviews})
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	if ci {
		_, err = tx.Exec(r.Context(), `INSERT INTO validation_runs(id,job_id,source_commit,policy_revision,status,observed_at,evidence) VALUES($1,$2,$3,'bootstrap-v1','success',now(),$4) ON CONFLICT(id) DO NOTHING`, r.PathValue("id")+":"+pull.Head.SHA, r.PathValue("id"), pull.Head.SHA, evidence)
		if err != nil {
			writeError(w, 500, "storage_error")
			return
		}
	}
	if pull.Merged && pull.MergeCommitSHA != "" {
		_, err = tx.Exec(r.Context(), `UPDATE pull_request_links SET merged_commit=$2 WHERE job_id=$1`, r.PathValue("id"), pull.MergeCommitSHA)
		if err != nil {
			writeError(w, 500, "storage_error")
			return
		}
	}
	_, err = tx.Exec(r.Context(), `UPDATE jobs SET integration_state=$2,updated_at=now() WHERE id=$1`, r.PathValue("id"), state)
	if err != nil || tx.Commit(r.Context()) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, map[string]any{"integrationState": state, "headCommit": pull.Head.SHA, "independentCI": ci, "reviewApproved": approved, "apiApproval": approvalHead == pull.Head.SHA, "merged": pull.Merged})
}

func (a *api) protectionVerified(r *http.Request, provider *forgejo.Adapter, repo, branch string) bool {
	if a.cfg.ForgejoCIContext == "" {
		return false
	}
	protection, err := provider.Protection(r.Context(), repo, branch)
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
