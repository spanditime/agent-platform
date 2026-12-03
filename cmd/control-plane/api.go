package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
)

type api struct {
	db  *pgxpool.Pool
	cfg config.ControlPlane
}

func newAPI(db *pgxpool.Pool, cfg config.ControlPlane) http.Handler {
	a := &api{db: db, cfg: cfg}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "alive"}) })
	m.HandleFunc("GET /readyz", a.ready)
	m.HandleFunc("POST /v1/projects", a.admin(a.createProject))
	m.HandleFunc("GET /v1/projects", a.admin(a.listProjects))
	m.HandleFunc("GET /v1/projects/{id}", a.admin(a.getProject))
	m.HandleFunc("POST /v1/projects/{id}/tasks", a.admin(a.createTask))
	m.HandleFunc("GET /v1/tasks/{id}", a.admin(a.getTask))
	m.HandleFunc("POST /v1/approvals", a.admin(a.createApproval))
	m.HandleFunc("GET /v1/approvals", a.admin(a.listApprovals))
	m.HandleFunc("GET /v1/jobs/{id}", a.admin(a.getJob))
	m.HandleFunc("POST /v1/jobs/{id}/publish", a.admin(a.publish))
	m.HandleFunc("POST /v1/jobs/{id}/reconcile", a.admin(a.reconcile))
	m.HandleFunc("POST /v1/events/forgejo", a.forgejoEvent)
	m.HandleFunc("POST /v1/workers/register", a.worker(a.registerWorker))
	m.HandleFunc("POST /v1/workers/{id}/claim", a.worker(a.claim))
	m.HandleFunc("POST /v1/attempts/{id}/heartbeat", a.worker(a.heartbeat))
	m.HandleFunc("POST /v1/attempts/{id}/complete", a.worker(a.complete))
	m.HandleFunc("/v1/", func(w http.ResponseWriter, _ *http.Request) { writeError(w, 501, "not_implemented") })
	return m
}

func (a *api) ready(w http.ResponseWriter, r *http.Request) {
	if a.db == nil || a.db.Ping(r.Context()) != nil {
		writeError(w, 503, "database_unavailable")
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ready"})
}

func (a *api) admin(next http.HandlerFunc) http.HandlerFunc {
	return a.authorize(a.cfg.AdminToken, next)
}
func (a *api) worker(next http.HandlerFunc) http.HandlerFunc {
	return a.authorize(a.cfg.WorkerToken, next)
}
func (a *api) authorize(expected string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		token := strings.TrimPrefix(auth, "Bearer ")
		if !strings.HasPrefix(auth, "Bearer ") || subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
			writeError(w, 401, "unauthorized")
			return
		}
		next(w, r)
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return errors.New("application/json required")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return errors.New("extra JSON value")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}
