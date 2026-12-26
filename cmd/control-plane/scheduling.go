package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type pgQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

type schedulingPolicy struct {
	MaxActiveAttempts    *int `json:"maxActiveAttempts"`
	MaxAttemptsPerWindow *int `json:"maxAttemptsPerWindow"`
	WindowSeconds        int  `json:"windowSeconds"`
	MaxRetries           int  `json:"maxRetries"`
	RetryBackoffSeconds  int  `json:"retryBackoffSeconds"`
	ReservedCapacity     int  `json:"reservedCapacity"`
}

func defaultSchedulingPolicy() schedulingPolicy {
	return schedulingPolicy{WindowSeconds: 3600, MaxRetries: 2, RetryBackoffSeconds: 30}
}

func loadPolicyRow(ctx context.Context, q pgQuerier, scope, scopeID string) (schedulingPolicy, bool, error) {
	var p schedulingPolicy
	var maxActive, maxWindow *int
	err := q.QueryRow(ctx, `SELECT max_active_attempts,max_attempts_per_window,window_seconds,max_retries,retry_backoff_seconds,reserved_capacity FROM scheduling_policies WHERE scope=$1 AND scope_id=$2`, scope, scopeID).Scan(&maxActive, &maxWindow, &p.WindowSeconds, &p.MaxRetries, &p.RetryBackoffSeconds, &p.ReservedCapacity)
	if errors.Is(err, pgx.ErrNoRows) {
		return schedulingPolicy{}, false, nil
	}
	if err != nil {
		return schedulingPolicy{}, false, err
	}
	p.MaxActiveAttempts = maxActive
	p.MaxAttemptsPerWindow = maxWindow
	return p, true, nil
}

func loadSchedulingPolicy(ctx context.Context, q pgQuerier, projectID string) (schedulingPolicy, error) {
	p := defaultSchedulingPolicy()
	if global, ok, err := loadPolicyRow(ctx, q, "global", ""); err != nil {
		return p, err
	} else if ok {
		p = global
	}
	if project, ok, err := loadPolicyRow(ctx, q, "project", projectID); err != nil {
		return p, err
	} else if ok {
		p = project
	}
	return p, nil
}

// quotaCapacity returns how many additional attempts may be dispatched now and
// a description of the most restrictive configured quota. remaining <= 0 means
// a configured quota is exhausted.
func (a *api) quotaCapacity(ctx context.Context, q pgQuerier, projectID string) (int, string, error) {
	remaining := 1 << 30
	limitReason := ""
	project, err := loadSchedulingPolicy(ctx, q, projectID)
	if err != nil {
		return 0, "", err
	}
	if project.MaxActiveAttempts != nil {
		var active int
		if err := q.QueryRow(ctx, `SELECT count(*) FROM delivery_queue WHERE project_id=$1 AND state IN ('queued','running','awaiting_review','awaiting_approval','approved')`, projectID).Scan(&active); err != nil {
			return 0, "", err
		}
		avail := *project.MaxActiveAttempts - active
		reason := fmt.Sprintf("project active attempt quota (%d/%d)", active, *project.MaxActiveAttempts)
		if avail < remaining {
			remaining = avail
			limitReason = reason
		}
	}
	if project.MaxAttemptsPerWindow != nil {
		var attempts int
		if err := q.QueryRow(ctx, `SELECT count(*) FROM attempts a JOIN jobs j ON j.id=a.job_id JOIN task_definitions t ON t.id=j.task_id AND t.revision=j.task_revision WHERE t.project_id=$1 AND a.started_at > now() - make_interval(secs => $2)`, projectID, project.WindowSeconds).Scan(&attempts); err != nil {
			return 0, "", err
		}
		avail := *project.MaxAttemptsPerWindow - attempts
		reason := fmt.Sprintf("project attempt budget (%d/%d per %ds)", attempts, *project.MaxAttemptsPerWindow, project.WindowSeconds)
		if avail < remaining {
			remaining = avail
			limitReason = reason
		}
	}
	global, ok, err := loadPolicyRow(ctx, q, "global", "")
	if err != nil {
		return 0, "", err
	}
	if ok && global.MaxActiveAttempts != nil {
		var active int
		if err := q.QueryRow(ctx, `SELECT count(*) FROM delivery_queue WHERE state IN ('queued','running','awaiting_review','awaiting_approval','approved')`).Scan(&active); err != nil {
			return 0, "", err
		}
		limit := *global.MaxActiveAttempts - global.ReservedCapacity
		if limit < 0 {
			limit = 0
		}
		avail := limit - active
		reason := fmt.Sprintf("global concurrency quota (%d/%d, reserved %d)", active, limit, global.ReservedCapacity)
		if avail < remaining {
			remaining = avail
			limitReason = reason
		}
	}
	if ok && global.MaxAttemptsPerWindow != nil {
		var attempts int
		if err := q.QueryRow(ctx, `SELECT count(*) FROM attempts WHERE started_at > now() - make_interval(secs => $1)`, global.WindowSeconds).Scan(&attempts); err != nil {
			return 0, "", err
		}
		avail := *global.MaxAttemptsPerWindow - attempts
		reason := fmt.Sprintf("global attempt budget (%d/%d per %ds)", attempts, *global.MaxAttemptsPerWindow, global.WindowSeconds)
		if avail < remaining {
			remaining = avail
			limitReason = reason
		}
	}
	if remaining < 0 {
		remaining = 0
	}
	return remaining, limitReason, nil
}

// emitFeedback records a bounded, credential-free feedback event in the outbox
// and best-effort delivers it to n8n when configured. Failures never affect
// scheduling or delivery.
func (a *api) emitFeedback(ctx context.Context, kind string, payload map[string]any) {
	if a.db == nil {
		return
	}
	body := map[string]any{"kind": kind}
	for key, value := range payload {
		body[key] = value
	}
	data, err := json.Marshal(body)
	if err != nil {
		return
	}
	id, err := randomID()
	if err != nil {
		return
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO event_outbox(id,kind,payload) VALUES($1,$2,$3)`, id, kind, data); err != nil {
		return
	}
	if a.cfg.N8NWebhookURL == "" {
		return
	}
	deliverCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(deliverCtx, http.MethodPost, a.cfg.N8NWebhookURL, bytes.NewReader(data))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		_, _ = a.db.Exec(context.Background(), `UPDATE event_outbox SET attempt_count=attempt_count+1 WHERE id=$1`, id)
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		_, _ = a.db.Exec(context.Background(), `UPDATE event_outbox SET delivered_at=now(),attempt_count=attempt_count+1 WHERE id=$1`, id)
	} else {
		_, _ = a.db.Exec(context.Background(), `UPDATE event_outbox SET attempt_count=attempt_count+1 WHERE id=$1`, id)
	}
}

type schedulingPolicyInput struct {
	MaxActiveAttempts    *int `json:"maxActiveAttempts"`
	MaxAttemptsPerWindow *int `json:"maxAttemptsPerWindow"`
	WindowSeconds        *int `json:"windowSeconds"`
	MaxRetries           *int `json:"maxRetries"`
	RetryBackoffSeconds  *int `json:"retryBackoffSeconds"`
	ReservedCapacity     *int `json:"reservedCapacity"`
}

func (in schedulingPolicyInput) policy() (schedulingPolicy, string) {
	p := defaultSchedulingPolicy()
	p.MaxActiveAttempts = in.MaxActiveAttempts
	p.MaxAttemptsPerWindow = in.MaxAttemptsPerWindow
	if in.WindowSeconds != nil {
		p.WindowSeconds = *in.WindowSeconds
	}
	if in.MaxRetries != nil {
		p.MaxRetries = *in.MaxRetries
	}
	if in.RetryBackoffSeconds != nil {
		p.RetryBackoffSeconds = *in.RetryBackoffSeconds
	}
	if in.ReservedCapacity != nil {
		p.ReservedCapacity = *in.ReservedCapacity
	}
	if p.MaxActiveAttempts != nil && (*p.MaxActiveAttempts < 1 || *p.MaxActiveAttempts > 1024) {
		return p, "invalid_max_active_attempts"
	}
	if p.MaxAttemptsPerWindow != nil && (*p.MaxAttemptsPerWindow < 1 || *p.MaxAttemptsPerWindow > 100000) {
		return p, "invalid_max_attempts_per_window"
	}
	if p.WindowSeconds < 1 || p.WindowSeconds > 2678400 {
		return p, "invalid_window_seconds"
	}
	if p.MaxRetries < 0 || p.MaxRetries > 20 {
		return p, "invalid_max_retries"
	}
	if p.RetryBackoffSeconds < 0 || p.RetryBackoffSeconds > 86400 {
		return p, "invalid_retry_backoff_seconds"
	}
	if p.ReservedCapacity < 0 || (p.MaxActiveAttempts != nil && p.ReservedCapacity >= *p.MaxActiveAttempts) {
		return p, "invalid_reserved_capacity"
	}
	return p, ""
}

func (a *api) putSchedulingPolicy(w http.ResponseWriter, r *http.Request, scope, scopeID string) {
	var in schedulingPolicyInput
	if readJSON(w, r, &in) != nil {
		writeError(w, 400, "invalid_scheduling_policy")
		return
	}
	policy, code := in.policy()
	if code != "" {
		writeError(w, 400, code)
		return
	}
	if _, err := a.db.Exec(r.Context(), `INSERT INTO scheduling_policies(scope,scope_id,max_active_attempts,max_attempts_per_window,window_seconds,max_retries,retry_backoff_seconds,reserved_capacity,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,now()) ON CONFLICT(scope,scope_id) DO UPDATE SET max_active_attempts=EXCLUDED.max_active_attempts,max_attempts_per_window=EXCLUDED.max_attempts_per_window,window_seconds=EXCLUDED.window_seconds,max_retries=EXCLUDED.max_retries,retry_backoff_seconds=EXCLUDED.retry_backoff_seconds,reserved_capacity=EXCLUDED.reserved_capacity,updated_at=now()`, scope, scopeID, policy.MaxActiveAttempts, policy.MaxAttemptsPerWindow, policy.WindowSeconds, policy.MaxRetries, policy.RetryBackoffSeconds, policy.ReservedCapacity); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditRequest(r, "scheduling.policy.update", scope+":"+scopeID)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"scope": scope, "scopeId": scopeID, "policy": policy})
}

func (a *api) putProjectSchedulingPolicy(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	var exists bool
	if err := a.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)`, projectID).Scan(&exists); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !exists {
		writeError(w, 404, "project_not_found")
		return
	}
	a.putSchedulingPolicy(w, r, "project", projectID)
}

func (a *api) putGlobalSchedulingPolicy(w http.ResponseWriter, r *http.Request) {
	a.putSchedulingPolicy(w, r, "global", "")
}

func (a *api) getSchedulingPolicies(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	if projectID != "" {
		var exists bool
		if err := a.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)`, projectID).Scan(&exists); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		if !exists {
			writeError(w, 404, "project_not_found")
			return
		}
	}
	global, globalSet, err := loadPolicyRow(r.Context(), a.db, "global", "")
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	response := map[string]any{
		"default": defaultSchedulingPolicy(),
		"global":  map[string]any{"configured": globalSet, "policy": global},
	}
	if projectID != "" {
		project, projectSet, err := loadPolicyRow(r.Context(), a.db, "project", projectID)
		if err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		response["project"] = map[string]any{"configured": projectSet, "policy": project}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, response)
}

func (a *api) cancelJobHandler(w http.ResponseWriter, r *http.Request) {
	a.cancelJobRequest(w, r, r.PathValue("id"))
}

func (a *api) cancelAttemptHandler(w http.ResponseWriter, r *http.Request) {
	var jobID string
	err := a.db.QueryRow(r.Context(), `SELECT job_id FROM attempts WHERE id=$1`, r.PathValue("id")).Scan(&jobID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "attempt_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.cancelJobRequest(w, r, jobID)
}

func (a *api) cancelJobRequest(w http.ResponseWriter, r *http.Request, jobID string) {
	var in struct {
		Reason string `json:"reason"`
	}
	if decodeOptionalJSON(w, r, &in) != nil || len(in.Reason) > 500 {
		writeError(w, 400, "invalid_cancel_request")
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "cancelled by administrator"
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	var executionState, integrationState, projectID string
	err = tx.QueryRow(r.Context(), `SELECT j.execution_state,j.integration_state,t.project_id FROM jobs j JOIN task_definitions t ON t.id=j.task_id AND t.revision=j.task_revision WHERE j.id=$1 FOR UPDATE OF j`, jobID).Scan(&executionState, &integrationState, &projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "job_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if integrationState == "merged" {
		writeError(w, 409, "job_already_merged")
		return
	}
	if executionState == "cancelled" {
		tx.Rollback(r.Context())
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]any{"jobId": jobID, "executionState": "cancelled", "cancelledAttempts": 0})
		return
	}
	attempts, err := tx.Exec(r.Context(), `UPDATE attempts SET state='cancelled',finished_at=now(),result=coalesce(result,'{}'::jsonb)||jsonb_build_object('cancelled',true,'reason',$2::text) WHERE job_id=$1 AND state IN ('running','reconciling')`, jobID, reason)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err := tx.Exec(r.Context(), `DELETE FROM leases WHERE job_id=$1`, jobID); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE jobs SET execution_state='cancelled',cancelled_at=coalesce(cancelled_at,now()),cancel_reason=$2,updated_at=now() WHERE id=$1`, jobID, reason); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE delivery_queue SET state='stopped',reason=$2,updated_at=now() WHERE job_id=$1`, jobID, "cancelled: "+reason); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditRequest(r, "job.cancel", jobID)
	a.emitFeedback(context.Background(), "job.cancelled", map[string]any{"projectId": projectID, "jobId": jobID, "reason": reason})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"jobId": jobID, "executionState": "cancelled", "cancelledAttempts": attempts.RowsAffected(), "reason": reason})
}

func (a *api) dispatchAllProjects(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT p.id FROM projects p LEFT JOIN project_dispatch_state s ON s.project_id=p.id ORDER BY coalesce(s.last_dispatched_at,'epoch'::timestamptz) asc, p.id asc`)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	projectIDs := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			writeError(w, 500, "storage_error")
			return
		}
		projectIDs = append(projectIDs, id)
	}
	rows.Close()
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	results := []dispatchResult{}
	for _, projectID := range projectIDs {
		result, err := a.dispatchProject(r.Context(), projectID)
		if errors.Is(err, errNoScan) {
			continue
		}
		if err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		results = append(results, result)
	}
	a.auditRequest(r, "queue.dispatch.all", fmt.Sprintf("%d", len(results)))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"projects": results})
}
