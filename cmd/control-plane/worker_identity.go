package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type workerContextKey struct{}

var workerUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func workerToken() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	value := hex.EncodeToString(b)
	hash := sha256.Sum256([]byte(value))
	return value, hash[:], nil
}

func newWorkerUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

type workerCapabilities struct {
	Runtime     string `json:"runtime"`
	Profile     string `json:"profile"`
	Environment string `json:"environment"`
}

func parseWorkerCapabilities(raw json.RawMessage) ([]byte, string) {
	if len(raw) == 0 || !json.Valid(raw) {
		return nil, "invalid_capabilities"
	}
	var capabilities workerCapabilities
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&capabilities); err != nil {
		return nil, "invalid_capabilities"
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, "invalid_capabilities"
	}
	if capabilities.Runtime != "opencode" || capabilities.Environment != "nix-flake" ||
		(capabilities.Profile != "disposable-fixture" && capabilities.Profile != "docker-sandbox") {
		return nil, "unsupported_capabilities"
	}
	normalized, err := json.Marshal(capabilities)
	if err != nil {
		return nil, "invalid_capabilities"
	}
	return normalized, ""
}

func (a *api) createWorker(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if readJSON(w, r, &in) != nil {
		writeError(w, 400, "invalid_worker")
		return
	}
	id := in.ID
	if id == "" {
		var err error
		if id, err = newWorkerUUID(); err != nil {
			writeError(w, 500, "id_error")
			return
		}
	} else if !workerUUID.MatchString(id) {
		writeError(w, 400, "invalid_worker")
		return
	}
	token, hash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	_, err = a.db.Exec(r.Context(), `INSERT INTO workers(id,capabilities,state,token_hash) VALUES($1,'{}','pending',$2)`, id, hash)
	if conflict(err) {
		writeError(w, 409, "worker_exists")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditRequest(r, "worker.create", id)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"id": id, "state": "pending", "capabilities": json.RawMessage(`{}`), "workerToken": token})
}

func (a *api) registerWorker(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !equalWorkerID(r, id) {
		writeError(w, 403, "wrong_worker")
		return
	}
	var in struct {
		Capabilities json.RawMessage `json:"capabilities"`
	}
	if readJSON(w, r, &in) != nil {
		writeError(w, 400, "invalid_capabilities")
		return
	}
	capabilities, code := parseWorkerCapabilities(in.Capabilities)
	if code != "" {
		writeError(w, 400, code)
		return
	}
	var state string
	var lastSeen time.Time
	err := a.db.QueryRow(r.Context(), `UPDATE workers SET capabilities=$2,last_seen_at=now() WHERE id=$1 AND state IN ('pending','active','paused') RETURNING state,last_seen_at`, id, capabilities).Scan(&state, &lastSeen)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 401, "unauthorized")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": id, "state": state, "capabilities": json.RawMessage(capabilities), "lastSeenAt": lastSeen})
}

func (a *api) getWorkerState(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !equalWorkerID(r, id) {
		writeError(w, 403, "wrong_worker")
		return
	}
	var state string
	var capabilities json.RawMessage
	var lastSeen time.Time
	var activatedAt *time.Time
	var loginRequired bool
	var loginMessage string
	var loginUpdated *time.Time
	err := a.db.QueryRow(r.Context(), `UPDATE workers SET last_seen_at=now() WHERE id=$1 AND state IN ('pending','active','paused') RETURNING state,capabilities,last_seen_at,activated_at,sandbox_login_required,sandbox_login_message,sandbox_login_updated_at`, id).Scan(&state, &capabilities, &lastSeen, &activatedAt, &loginRequired, &loginMessage, &loginUpdated)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 401, "unauthorized")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": id, "state": state, "capabilities": capabilities, "lastSeenAt": lastSeen, "activatedAt": activatedAt, "sandboxLoginRequired": loginRequired, "sandboxLoginMessage": loginMessage, "sandboxLoginUpdatedAt": loginUpdated})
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
		err := a.db.QueryRow(r.Context(), `SELECT id FROM workers WHERE token_hash=$1 AND state IN ('pending','active','paused')`, hash[:]).Scan(&id)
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
	rows, err := a.db.Query(r.Context(), `SELECT id,state,capabilities,last_seen_at,created_at,activated_at,sandbox_login_required,sandbox_login_message,sandbox_login_updated_at FROM workers ORDER BY id`)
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
		var createdAt time.Time
		var activatedAt *time.Time
		var loginRequired bool
		var loginMessage string
		var loginUpdated *time.Time
		if rows.Scan(&id, &state, &capabilities, &lastSeen, &createdAt, &activatedAt, &loginRequired, &loginMessage, &loginUpdated) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"id": id, "state": state, "capabilities": capabilities, "lastSeenAt": lastSeen, "createdAt": createdAt, "activatedAt": activatedAt, "sandboxLoginRequired": loginRequired, "sandboxLoginMessage": loginMessage, "sandboxLoginUpdatedAt": loginUpdated})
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
	var lastSeen *time.Time
	var createdAt time.Time
	var activatedAt *time.Time
	var loginRequired bool
	var loginMessage string
	var loginUpdated *time.Time
	err := a.db.QueryRow(r.Context(), `SELECT id,state,capabilities,last_seen_at,created_at,activated_at,sandbox_login_required,sandbox_login_message,sandbox_login_updated_at FROM workers WHERE id=$1`, r.PathValue("id")).Scan(&id, &state, &capabilities, &lastSeen, &createdAt, &activatedAt, &loginRequired, &loginMessage, &loginUpdated)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "worker_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": id, "state": state, "capabilities": capabilities, "lastSeenAt": lastSeen, "createdAt": createdAt, "activatedAt": activatedAt, "sandboxLoginRequired": loginRequired, "sandboxLoginMessage": loginMessage, "sandboxLoginUpdatedAt": loginUpdated})
}

func (a *api) setWorkerState(w http.ResponseWriter, r *http.Request) {
	state := r.PathValue("state")
	id := r.PathValue("id")
	if state != "paused" && state != "active" && state != "revoked" {
		writeError(w, 400, "invalid_state")
		return
	}
	if state == "revoked" && !a.requireRecentAuth(w, r) {
		return
	}
	var query string
	switch state {
	case "active":
		query = `UPDATE workers SET state='active',activated_at=coalesce(activated_at,now()) WHERE id=$1 AND state IN ('pending','paused','active')`
	case "paused":
		query = `UPDATE workers SET state='paused' WHERE id=$1 AND state IN ('pending','active','paused')`
	case "revoked":
		query = `UPDATE workers SET state='revoked',token_hash=NULL,auth_hash=NULL,enrollment_hash=NULL WHERE id=$1 AND state IN ('pending','active','paused')`
	}
	command, err := a.db.Exec(r.Context(), query, id)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if command.RowsAffected() != 1 {
		var exists bool
		if err := a.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM workers WHERE id=$1)`, id).Scan(&exists); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		if exists {
			writeError(w, 409, "invalid_worker_state")
		} else {
			writeError(w, 404, "worker_not_found")
		}
		return
	}
	a.auditRequest(r, "worker.state", id+":"+state)
	writeJSON(w, 200, map[string]string{"id": id, "state": state})
}

func (a *api) rotateWorker(w http.ResponseWriter, r *http.Request) {
	if !a.requireRecentAuth(w, r) {
		return
	}
	id := r.PathValue("id")
	token, hash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	command, err := a.db.Exec(r.Context(), `UPDATE workers SET token_hash=$2 WHERE id=$1 AND state IN ('pending','active','paused')`, id, hash)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if command.RowsAffected() != 1 {
		writeError(w, 404, "worker_not_found")
		return
	}
	a.auditRequest(r, "worker.rotate", id)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]string{"id": id, "workerToken": token})
}

func equalWorkerID(r *http.Request, id string) bool {
	return subtle.ConstantTimeCompare([]byte(authenticatedWorkerID(r)), []byte(id)) == 1
}
