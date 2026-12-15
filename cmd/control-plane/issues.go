package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type issueRow struct {
	id, issueKey, kind, severity, capability, status string
	projectID, taskID, jobID, attemptID              *string
	taskRevision                                     *int64
	evidence                                         json.RawMessage
	resolution, resolvedBy, resultingRevision        *string
	resolvedAt                                       *time.Time
	createdAt, updatedAt                             time.Time
}

func scanIssue(row pgx.Row) (issueRow, error) {
	var item issueRow
	err := row.Scan(&item.id, &item.issueKey, &item.kind, &item.severity, &item.projectID, &item.taskID, &item.taskRevision, &item.jobID, &item.attemptID, &item.capability, &item.evidence, &item.status, &item.resolution, &item.resolvedBy, &item.resolvedAt, &item.resultingRevision, &item.createdAt, &item.updatedAt)
	return item, err
}

const issueColumns = `id,issue_key,kind,severity,project_id,task_id,task_revision,job_id,attempt_id,coalesce(capability,''),evidence,status,resolution,resolved_by,resolved_at,resulting_revision,created_at,updated_at`

func issuePayload(item issueRow) map[string]any {
	payload := map[string]any{
		"id": item.id, "issueKey": item.issueKey, "kind": item.kind, "severity": item.severity,
		"projectId": item.projectID, "taskId": item.taskID, "jobId": item.jobID, "attemptId": item.attemptID,
		"capability": item.capability, "evidence": item.evidence, "status": item.status,
		"resolution": item.resolution, "resolvedBy": item.resolvedBy, "resolvedAt": item.resolvedAt,
		"resultingRevision": item.resultingRevision, "createdAt": item.createdAt, "updatedAt": item.updatedAt,
	}
	if item.taskRevision != nil {
		payload["taskRevision"] = *item.taskRevision
	}
	return payload
}

func (a *api) listIssues(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	rows, err := a.db.Query(r.Context(), `SELECT `+issueColumns+` FROM issues WHERE ($1='' OR status=$1) AND ($2='' OR kind=$2) AND ($3='' OR task_id=$3) AND ($4='' OR job_id=$4) AND ($5='' OR attempt_id=$5) AND ($6='' OR project_id=$6) ORDER BY created_at,id`, query.Get("status"), query.Get("kind"), query.Get("taskId"), query.Get("jobId"), query.Get("attemptId"), query.Get("projectId"))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		item, err := scanIssue(rows)
		if err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, issuePayload(item))
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

func (a *api) getIssue(w http.ResponseWriter, r *http.Request) {
	item, err := scanIssue(a.db.QueryRow(r.Context(), `SELECT `+issueColumns+` FROM issues WHERE id=$1`, r.PathValue("id")))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "issue_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, issuePayload(item))
}

func (a *api) resolveIssue(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Resolution        string `json:"resolution"`
		ResultingRevision string `json:"resultingRevision"`
	}
	if readJSON(w, r, &in) != nil || strings.TrimSpace(in.Resolution) == "" || len(in.Resolution) > 2000 || len(in.ResultingRevision) > 128 {
		writeError(w, 400, "invalid_resolution")
		return
	}
	resolver := adminFromContext(r).Username
	if resolver == "" {
		resolver = "legacy-admin"
	}
	var resultingRevision *string
	if strings.TrimSpace(in.ResultingRevision) != "" {
		value := strings.TrimSpace(in.ResultingRevision)
		resultingRevision = &value
	}
	command, err := a.db.Exec(r.Context(), `UPDATE issues SET status='resolved',resolution=$2,resolved_by=$3,resolved_at=now(),resulting_revision=$4,updated_at=now() WHERE id=$1 AND status='open'`, r.PathValue("id"), strings.TrimSpace(in.Resolution), resolver, resultingRevision)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if command.RowsAffected() != 1 {
		var exists bool
		if err := a.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM issues WHERE id=$1)`, r.PathValue("id")).Scan(&exists); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		if exists {
			writeError(w, 409, "issue_already_resolved")
		} else {
			writeError(w, 404, "issue_not_found")
		}
		return
	}
	a.auditRequest(r, "issue.resolve", r.PathValue("id"))
	item, err := scanIssue(a.db.QueryRow(r.Context(), `SELECT `+issueColumns+` FROM issues WHERE id=$1`, r.PathValue("id")))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, issuePayload(item))
}

func (a *api) issuesForTask(r *http.Request, taskID string, revision int64) ([]map[string]any, error) {
	rows, err := a.db.Query(r.Context(), `SELECT `+issueColumns+` FROM issues WHERE task_id=$1 AND (task_revision=$2 OR task_revision IS NULL) AND status='open' ORDER BY created_at,id`, taskID, revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		item, err := scanIssue(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, issuePayload(item))
	}
	return items, rows.Err()
}

func (a *api) issuesForJob(r *http.Request, jobID string) ([]map[string]any, error) {
	rows, err := a.db.Query(r.Context(), `SELECT `+issueColumns+` FROM issues WHERE job_id=$1 AND status='open' ORDER BY created_at,id`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		item, err := scanIssue(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, issuePayload(item))
	}
	return items, rows.Err()
}

func (a *api) openIssuesSummary(r *http.Request) ([]map[string]any, error) {
	rows, err := a.db.Query(r.Context(), `SELECT `+issueColumns+` FROM issues WHERE status='open' ORDER BY created_at DESC,id LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		item, err := scanIssue(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, issuePayload(item))
	}
	return items, rows.Err()
}
