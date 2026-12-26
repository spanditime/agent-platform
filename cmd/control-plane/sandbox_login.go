package main

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type sandboxLoginView struct {
	ID          string     `json:"id"`
	WorkerID    string     `json:"workerId"`
	Status      string     `json:"status"`
	LoginURL    string     `json:"loginUrl"`
	UserCode    string     `json:"userCode"`
	Message     string     `json:"message"`
	RequestedBy string     `json:"requestedBy"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	CompletedAt *time.Time `json:"completedAt"`
}

const sandboxLoginColumns = `id,worker_id,status,login_url,user_code,message,requested_by,created_at,updated_at,completed_at`

func scanSandboxLogin(row pgx.Row) (sandboxLoginView, error) {
	var view sandboxLoginView
	err := row.Scan(&view.ID, &view.WorkerID, &view.Status, &view.LoginURL, &view.UserCode, &view.Message, &view.RequestedBy, &view.CreatedAt, &view.UpdatedAt, &view.CompletedAt)
	return view, err
}

func (a *api) reportWorkerHealth(w http.ResponseWriter, r *http.Request) {
	workerID := r.PathValue("id")
	if !equalWorkerID(r, workerID) {
		writeError(w, 403, "wrong_worker")
		return
	}
	var in struct {
		SandboxLoginRequired bool   `json:"sandboxLoginRequired"`
		Message              string `json:"message"`
	}
	if readJSON(w, r, &in) != nil || len(in.Message) > 500 {
		writeError(w, 400, "invalid_worker_health")
		return
	}
	var required bool
	var message string
	var updated time.Time
	err := a.db.QueryRow(r.Context(), `UPDATE workers SET sandbox_login_required=$2,sandbox_login_message=$3,sandbox_login_updated_at=now() WHERE id=$1 AND state<>'revoked' RETURNING sandbox_login_required,sandbox_login_message,sandbox_login_updated_at`, workerID, in.SandboxLoginRequired, strings.TrimSpace(in.Message)).Scan(&required, &message, &updated)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 401, "unauthorized")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"workerId": workerID, "sandboxLoginRequired": required, "sandboxLoginMessage": message, "sandboxLoginUpdatedAt": updated})
}

func (a *api) requestSandboxLogin(w http.ResponseWriter, r *http.Request) {
	workerID := r.PathValue("id")
	var state string
	err := a.db.QueryRow(r.Context(), `SELECT state FROM workers WHERE id=$1`, workerID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "worker_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if state == "revoked" {
		writeError(w, 409, "worker_revoked")
		return
	}
	requestedBy := adminFromContext(r).Username
	if requestedBy == "" {
		requestedBy = "legacy-admin"
	}
	id, err := randomID()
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
	if _, err := tx.Exec(r.Context(), `UPDATE worker_sandbox_logins SET status='cancelled',message='superseded by a new login request',updated_at=now(),completed_at=now() WHERE worker_id=$1 AND status IN ('requested','starting','awaiting')`, workerID); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err := tx.Exec(r.Context(), `INSERT INTO worker_sandbox_logins(id,worker_id,status,requested_by) VALUES($1,$2,'requested',$3)`, id, workerID, requestedBy); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	view, err := scanSandboxLogin(tx.QueryRow(r.Context(), `SELECT `+sandboxLoginColumns+` FROM worker_sandbox_logins WHERE id=$1`, id))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditRequest(r, "worker.sandbox-login.request", workerID+":"+id)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"login": view})
}

func (a *api) getSandboxLogin(w http.ResponseWriter, r *http.Request) {
	workerID := r.PathValue("id")
	var required bool
	var message string
	var updated *time.Time
	err := a.db.QueryRow(r.Context(), `SELECT sandbox_login_required,sandbox_login_message,sandbox_login_updated_at FROM workers WHERE id=$1`, workerID).Scan(&required, &message, &updated)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "worker_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	view, err := scanSandboxLogin(a.db.QueryRow(r.Context(), `SELECT `+sandboxLoginColumns+` FROM worker_sandbox_logins WHERE worker_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, workerID))
	var login any
	if err == nil {
		login = view
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"workerId": workerID, "sandboxLoginRequired": required, "sandboxLoginMessage": message, "sandboxLoginUpdatedAt": updated, "login": login})
}

func (a *api) pendingSandboxLogin(w http.ResponseWriter, r *http.Request) {
	workerID := r.PathValue("id")
	if !equalWorkerID(r, workerID) {
		writeError(w, 403, "wrong_worker")
		return
	}
	view, err := scanSandboxLogin(a.db.QueryRow(r.Context(), `SELECT `+sandboxLoginColumns+` FROM worker_sandbox_logins WHERE worker_id=$1 AND status IN ('requested','starting') ORDER BY created_at DESC,id DESC LIMIT 1`, workerID))
	if errors.Is(err, pgx.ErrNoRows) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]any{"login": nil})
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"login": view})
}

func (a *api) updateSandboxLogin(w http.ResponseWriter, r *http.Request) {
	workerID := r.PathValue("id")
	if !equalWorkerID(r, workerID) {
		writeError(w, 403, "wrong_worker")
		return
	}
	loginID := r.PathValue("loginId")
	var in struct {
		Status   string `json:"status"`
		LoginURL string `json:"loginUrl"`
		UserCode string `json:"userCode"`
		Message  string `json:"message"`
	}
	if readJSON(w, r, &in) != nil || len(in.LoginURL) > 1000 || len(in.UserCode) > 100 || len(in.Message) > 500 {
		writeError(w, 400, "invalid_sandbox_login")
		return
	}
	switch in.Status {
	case "starting", "awaiting", "authenticated", "failed", "cancelled":
	default:
		writeError(w, 400, "invalid_sandbox_login")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	view, err := scanSandboxLogin(tx.QueryRow(r.Context(), `UPDATE worker_sandbox_logins SET status=$3,login_url=CASE WHEN $4<>'' THEN $4 ELSE login_url END,user_code=CASE WHEN $5<>'' THEN $5 ELSE user_code END,message=$6,updated_at=now(),completed_at=CASE WHEN $3 IN ('authenticated','failed','cancelled') THEN now() ELSE completed_at END WHERE id=$1 AND worker_id=$2 AND status IN ('requested','starting','awaiting') RETURNING `+sandboxLoginColumns, loginID, workerID, in.Status, in.LoginURL, in.UserCode, in.Message))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 409, "sandbox_login_not_active")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if in.Status == "authenticated" {
		if _, err := tx.Exec(r.Context(), `UPDATE workers SET sandbox_login_required=false,sandbox_login_message='',sandbox_login_updated_at=now() WHERE id=$1`, workerID); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"login": view})
}
