package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/spanditime/agent-platform/internal/adapters/forgejo"
	"github.com/spanditime/agent-platform/internal/domain/changequeue"
	gate "github.com/spanditime/agent-platform/internal/domain/integration"
)

type observedAPIError struct {
	Status int
	Code   string
}

func (e *observedAPIError) Error() string { return e.Code }

type jobObservation struct {
	JobID          string
	ProjectID      string
	TaskID         string
	TaskRevision   int64
	QueueChangeID  string
	QueueTaskID    string
	Repo           string
	Number         int64
	ExpectedHead   string
	StableBranch   string
	Pull           forgejo.Pull
	Reviews        []forgejo.Review
	Statuses       []forgejo.Status
	IndependentCI  bool
	ReviewApproved bool
	ApprovalHead   string
	CIFailed       bool
	State          string
	Evidence       []byte
}

func (a *api) observeJob(ctx context.Context, jobID string, provider *forgejo.Adapter) (jobObservation, error) {
	var obs jobObservation
	obs.JobID = jobID
	err := a.db.QueryRow(ctx, `SELECT l.forgejo_repository,l.pull_request_number,l.head_commit,p.stable_branch,p.id,j.task_id,j.task_revision,coalesce(q.change_id,''),coalesce(q.task_id,'') FROM pull_request_links l JOIN jobs j ON j.id=l.job_id JOIN task_definitions t ON t.id=j.task_id AND t.revision=j.task_revision JOIN projects p ON p.id=t.project_id LEFT JOIN delivery_queue q ON q.job_id=j.id WHERE l.job_id=$1`, jobID).Scan(&obs.Repo, &obs.Number, &obs.ExpectedHead, &obs.StableBranch, &obs.ProjectID, &obs.TaskID, &obs.TaskRevision, &obs.QueueChangeID, &obs.QueueTaskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return obs, &observedAPIError{Status: 404, Code: "publication_not_found"}
	}
	if err != nil {
		return obs, err
	}
	if !a.protectionVerified(ctx, provider, obs.Repo, obs.StableBranch) {
		return obs, &observedAPIError{Status: 409, Code: "forgejo_protection_unverified"}
	}
	pull, err := provider.Pull(ctx, obs.Repo, obs.Number)
	if err != nil {
		return obs, &observedAPIError{Status: 502, Code: "forgejo_observation_failed"}
	}
	obs.Pull = pull
	reviews, err := provider.Reviews(ctx, obs.Repo, obs.Number)
	if err != nil {
		return obs, &observedAPIError{Status: 502, Code: "forgejo_review_observation_failed"}
	}
	obs.Reviews = reviews
	statuses, err := provider.Statuses(ctx, obs.Repo, pull.Head.SHA)
	if err != nil {
		return obs, &observedAPIError{Status: 502, Code: "forgejo_status_observation_failed"}
	}
	obs.Statuses = statuses
	for _, review := range reviews {
		if strings.EqualFold(review.State, "APPROVED") && review.CommitID == pull.Head.SHA {
			obs.ReviewApproved = true
			break
		}
	}
	var latest *forgejo.Status
	for _, status := range statuses {
		if status.Context == a.cfg.ForgejoCIContext && a.cfg.ForgejoCIContext != "" && (latest == nil || status.ID > latest.ID) {
			copy := status
			latest = &copy
		}
	}
	if latest != nil {
		switch latest.State {
		case "failure", "error":
			obs.CIFailed = true
		case "success":
			if a.cfg.ForgejoCIActor != "" {
				obs.IndependentCI = latest.Creator != nil && latest.Creator.Login == a.cfg.ForgejoCIActor
			} else {
				obs.IndependentCI = latest.Creator == nil && strings.HasPrefix(latest.TargetURL, "/"+obs.Repo+"/actions/runs/")
			}
		}
	}
	if err := a.db.QueryRow(ctx, `SELECT reviewed_commit FROM approvals WHERE job_id=$1 AND reviewed_commit=$2 ORDER BY observed_at DESC LIMIT 1`, jobID, pull.Head.SHA).Scan(&obs.ApprovalHead); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return obs, err
	}
	obs.State = gate.Evaluate(gate.Observation{ExpectedHead: obs.ExpectedHead, ActualHead: pull.Head.SHA, ApprovedHead: obs.ApprovalHead, ReviewApproved: obs.ReviewApproved, IndependentCIPassed: obs.IndependentCI, Merged: pull.Merged, MergedCommit: pull.MergeCommitSHA})
	obs.Evidence, _ = json.Marshal(map[string]any{"repository": obs.Repo, "pullRequestNumber": obs.Number, "head": pull.Head.SHA, "statuses": statuses, "reviews": reviews})
	return obs, nil
}

func openQueueBlocker(ctx context.Context, tx pgx.Tx, projectID, revision string, blocker changequeue.Blocker) error {
	key := blocker.Key()
	_, err := tx.Exec(ctx, `INSERT INTO project_blockers(id,project_id,blocker_key,source_revision,change_id,task_id,kind,reason,status,first_seen_at,last_seen_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'open',now(),now()) ON CONFLICT(project_id,blocker_key) DO UPDATE SET source_revision=EXCLUDED.source_revision,last_seen_at=now(),status='open',resolved_at=NULL,resolved_by=NULL,resolution=NULL,resolved_source_revision=NULL`, blockerID(projectID, key), projectID, key, revision, blocker.ChangeID, blocker.TaskID, blocker.Kind, blocker.Reason)
	return err
}

func (a *api) recordReconcile(ctx context.Context, obs jobObservation) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if obs.IndependentCI {
		if _, err := tx.Exec(ctx, `INSERT INTO validation_runs(id,job_id,source_commit,policy_revision,status,observed_at,evidence) VALUES($1,$2,$3,'bootstrap-v1','success',now(),$4) ON CONFLICT(id) DO NOTHING`, obs.JobID+":"+obs.Pull.Head.SHA, obs.JobID, obs.Pull.Head.SHA, obs.Evidence); err != nil {
			return err
		}
	}
	if obs.Pull.Merged && obs.Pull.MergeCommitSHA != "" {
		if _, err := tx.Exec(ctx, `UPDATE pull_request_links SET merged_commit=$2 WHERE job_id=$1`, obs.JobID, obs.Pull.MergeCommitSHA); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE jobs SET integration_state=$2,updated_at=now() WHERE id=$1`, obs.JobID, obs.State); err != nil {
		return err
	}
	var queueID, changeID, taskID, currentState, sourceRevision string
	err = tx.QueryRow(ctx, `SELECT id,change_id,task_id,state,source_revision FROM delivery_queue WHERE job_id=$1 FOR UPDATE`, obs.JobID).Scan(&queueID, &changeID, &taskID, &currentState, &sourceRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}
	queueState := "awaiting_review"
	queueReason := "awaiting review"
	var blocker *changequeue.Blocker
	switch obs.State {
	case "merged":
		queueState = "delivered"
		queueReason = ""
	case "rejected":
		queueState = "stopped"
		queueReason = "review-changes: approval invalidated or pull rejected"
		blocker = &changequeue.Blocker{Kind: changequeue.BlockerReviewChanges, ChangeID: changeID, TaskID: taskID, Reason: "approval invalidated or pull rejected"}
	case "reconciling":
		if obs.ExpectedHead != obs.Pull.Head.SHA {
			queueState = "stopped"
			queueReason = "review-changes: reviewed head moved before merge"
			blocker = &changequeue.Blocker{Kind: changequeue.BlockerReviewChanges, ChangeID: changeID, TaskID: taskID, Reason: "reviewed head moved before merge"}
		} else {
			queueState = "awaiting_review"
			queueReason = "reconciling publication state"
		}
	case "awaiting_approval":
		if obs.CIFailed {
			queueState = "stopped"
			queueReason = "validation-failed: independent CI failed"
			blocker = &changequeue.Blocker{Kind: changequeue.BlockerValidationFailed, ChangeID: changeID, TaskID: taskID, Reason: "independent CI failed"}
		} else {
			queueState = "awaiting_approval"
			queueReason = "awaiting human approval"
		}
	case "approved":
		queueState = "approved"
		queueReason = "human approved and CI passed; ready to merge"
	}
	if _, err := tx.Exec(ctx, `UPDATE delivery_queue SET state=$2,reason=$3,pull_request_number=$4,delivered_at=CASE WHEN $2='delivered' THEN COALESCE(delivered_at,now()) ELSE delivered_at END,updated_at=now() WHERE id=$1`, queueID, queueState, queueReason, obs.Number); err != nil {
		return err
	}
	if blocker != nil {
		if err := openQueueBlocker(ctx, tx, obs.ProjectID, sourceRevision, *blocker); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	switch {
	case obs.State == "merged":
		a.emitFeedback(ctx, "job.merged", map[string]any{"projectId": obs.ProjectID, "jobId": obs.JobID, "changeId": obs.QueueChangeID, "taskId": obs.QueueTaskID, "pullRequestNumber": obs.Number})
	case obs.State == "awaiting_approval":
		a.emitFeedback(ctx, "approval.requested", map[string]any{"projectId": obs.ProjectID, "jobId": obs.JobID, "changeId": obs.QueueChangeID, "taskId": obs.QueueTaskID, "pullRequestNumber": obs.Number})
	case obs.State == "rejected":
		a.emitFeedback(ctx, "blocker.created", map[string]any{"projectId": obs.ProjectID, "jobId": obs.JobID, "changeId": obs.QueueChangeID, "taskId": obs.QueueTaskID, "kind": changequeue.BlockerReviewChanges, "reason": "approval invalidated or pull rejected"})
	}
	return nil
}

func (a *api) continueAfterMerge(ctx context.Context, projectID string) (map[string]any, error) {
	var repositoryURL, stableBranch string
	if err := a.db.QueryRow(ctx, `SELECT repository_url,stable_branch FROM projects WHERE id=$1`, projectID).Scan(&repositoryURL, &stableBranch); err != nil {
		return nil, err
	}
	src := a.queueSrc()
	revision, err := src.StableRevision(ctx, repositoryURL, stableBranch)
	if err != nil || !commitID.MatchString(revision) {
		return nil, errors.New("stable revision unavailable")
	}
	summary, err := a.scanRevision(ctx, src, projectID, repositoryURL, revision)
	if err != nil {
		return nil, err
	}
	dispatch, err := a.dispatchProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"sourceRevision": revision, "rescan": summary, "dispatch": dispatch}, nil
}

func (a *api) mergeJob(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Message string `json:"message"`
	}
	if decodeOptionalJSON(w, r, &in) != nil {
		writeError(w, 400, "invalid_merge_request")
		return
	}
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
	if obs.State != "approved" {
		writeError(w, 409, "integration_not_approved")
		return
	}
	message := strings.TrimSpace(in.Message)
	if message == "" {
		message = "Merge human-approved change " + obs.QueueChangeID + ":" + obs.QueueTaskID
	}
	if err := provider.MergePull(r.Context(), obs.Repo, obs.Number, obs.ExpectedHead, message); err != nil {
		writeError(w, 502, "forgejo_merge_failed")
		return
	}
	observed, err := a.observeJob(r.Context(), r.PathValue("id"), provider)
	if err != nil {
		writeError(w, 502, "forgejo_merge_observation_failed")
		return
	}
	if err := a.recordReconcile(r.Context(), observed); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	response := map[string]any{"merged": observed.Pull.Merged, "integrationState": observed.State, "headCommit": observed.Pull.Head.SHA}
	if observed.State == "merged" {
		if continuation, continuationErr := a.continueAfterMerge(r.Context(), observed.ProjectID); continuationErr == nil {
			response["continuation"] = continuation
		} else {
			response["continuationError"] = "stable_branch_rescan_failed"
		}
	}
	a.auditRequest(r, "job.merge", r.PathValue("id"))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, response)
}
