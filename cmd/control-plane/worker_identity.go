package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type workerContextKey struct{}

func workerToken() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	value := hex.EncodeToString(b)
	hash := sha256.Sum256([]byte(value))
	return value, hash[:], nil
}

func (a *api) createWorker(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if readJSON(w, r, &in) != nil || !identifier.MatchString(in.ID) {
		writeError(w, 400, "invalid_worker")
		return
	}
	token, hash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	_, err = a.db.Exec(r.Context(), `INSERT INTO workers(id,capabilities,state,enrollment_hash) VALUES($1,'{}','pending',$2)`, in.ID, hash)
	if conflict(err) {
		writeError(w, 409, "worker_exists")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditRequest(r, "worker.create", in.ID)
	writeJSON(w, 201, map[string]string{"id": in.ID, "enrollmentToken": token})
}

func (a *api) enrollWorker(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID              string          `json:"id"`
		EnrollmentToken string          `json:"enrollmentToken"`
		Capabilities    json.RawMessage `json:"capabilities"`
	}
	if readJSON(w, r, &in) != nil || !identifier.MatchString(in.ID) || len(in.EnrollmentToken) != 64 || !json.Valid(in.Capabilities) {
		writeError(w, 400, "invalid_enrollment")
		return
	}
	var capability struct {
		Runtime     string `json:"runtime"`
		Profile     string `json:"profile"`
		Environment string `json:"environment"`
	}
	if json.Unmarshal(in.Capabilities, &capability) != nil || capability.Runtime != "opencode" || capability.Profile != "disposable-fixture" || capability.Environment != "nix-flake" {
		writeError(w, 400, "unsupported_capabilities")
		return
	}
	token, hash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	enrollmentHash := sha256.Sum256([]byte(in.EnrollmentToken))
	command, err := a.db.Exec(r.Context(), `UPDATE workers SET state='active',enrollment_hash=NULL,auth_hash=$3,capabilities=$4,last_seen_at=now() WHERE id=$1 AND state='pending' AND enrollment_hash=$2`, in.ID, enrollmentHash[:], hash, in.Capabilities)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if command.RowsAffected() != 1 {
		writeError(w, 401, "invalid_enrollment")
		return
	}
	writeJSON(w, 200, map[string]string{"id": in.ID, "workerToken": token})
}

func (a *api) authenticatedWorker(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") || len(auth) != len("Bearer ")+64 {
			writeError(w, 401, "unauthorized")
			return
		}
		hash := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
		var id string
		err := a.db.QueryRow(r.Context(), `SELECT id FROM workers WHERE auth_hash=$1 AND state IN ('active','paused')`, hash[:]).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, 401, "unauthorized")
			return
		}
		if err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), workerContextKey{}, id)))
	}
}

func authenticatedWorkerID(r *http.Request) string {
	id, _ := r.Context().Value(workerContextKey{}).(string)
	return id
}

func (a *api) listWorkers(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT id,state,capabilities,last_seen_at FROM workers ORDER BY id`)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, state string
		var capabilities json.RawMessage
		var lastSeen *time.Time
		if rows.Scan(&id, &state, &capabilities, &lastSeen) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"id": id, "state": state, "capabilities": capabilities, "lastSeenAt": lastSeen})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

func (a *api) getWorker(w http.ResponseWriter, r *http.Request) {
	var id, state string
	var capabilities json.RawMessage
	err := a.db.QueryRow(r.Context(), `SELECT id,state,capabilities FROM workers WHERE id=$1`, r.PathValue("id")).Scan(&id, &state, &capabilities)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "worker_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, map[string]any{"id": id, "state": state, "capabilities": capabilities})
}

func (a *api) setWorkerState(w http.ResponseWriter, r *http.Request) {
	state := r.PathValue("state")
	if state != "paused" && state != "active" && state != "revoked" {
		writeError(w, 400, "invalid_state")
		return
	}
	if state == "revoked" && !a.requireRecentAuth(w, r) {
		return
	}
	command, err := a.db.Exec(r.Context(), `UPDATE workers SET state=$2,enrollment_hash=CASE WHEN $2='revoked' THEN NULL ELSE enrollment_hash END,auth_hash=CASE WHEN $2='revoked' THEN NULL ELSE auth_hash END WHERE id=$1 AND state IN ('active','paused')`, r.PathValue("id"), state)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if command.RowsAffected() != 1 {
		writeError(w, 404, "worker_not_found")
		return
	}
	a.auditRequest(r, "worker.state", r.PathValue("id")+":"+state)
	writeJSON(w, 200, map[string]string{"id": r.PathValue("id"), "state": state})
}

func (a *api) rotateWorker(w http.ResponseWriter, r *http.Request) {
	if !a.requireRecentAuth(w, r) {
		return
	}
	token, hash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	command, err := a.db.Exec(r.Context(), `UPDATE workers SET auth_hash=$2 WHERE id=$1 AND state IN ('active','paused')`, r.PathValue("id"), hash)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if command.RowsAffected() != 1 {
		writeError(w, 404, "worker_not_found")
		return
	}
	a.auditRequest(r, "worker.rotate", r.PathValue("id"))
	writeJSON(w, 200, map[string]string{"id": r.PathValue("id"), "workerToken": token})
}

func equalWorkerID(r *http.Request, id string) bool {
	return subtle.ConstantTimeCompare([]byte(authenticatedWorkerID(r)), []byte(id)) == 1
}
