package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
)

type api struct {
	db           *pgxpool.Pool
	cfg          config.ControlPlane
	oauthMu      sync.Mutex
	oauthPending map[string]oauthPending
	oauthHTTP    *http.Client
}

func newAPI(db *pgxpool.Pool, cfg config.ControlPlane) http.Handler {
	a := &api{db: db, cfg: cfg, oauthPending: map[string]oauthPending{}, oauthHTTP: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "alive"}) })
	m.HandleFunc("GET /readyz", a.ready)
	m.HandleFunc("POST /v1/projects", a.admin(a.createProject))
	m.HandleFunc("GET /v1/projects", a.admin(a.listProjects))
	m.HandleFunc("GET /v1/projects/{id}", a.admin(a.getProject))
	m.HandleFunc("PUT /v1/projects/{id}/models/{kind}", a.admin(a.setProjectModel))
	m.HandleFunc("GET /v1/projects/{id}/models", a.admin(a.listProjectModels))
	m.HandleFunc("POST /v1/models", a.admin(a.createModel))
	m.HandleFunc("POST /v1/providers", a.admin(a.createAPIProvider))
	m.HandleFunc("GET /v1/providers", a.admin(a.listAPIProviders))
	m.HandleFunc("PUT /v1/providers/{id}", a.admin(a.updateAPIProvider))
	m.HandleFunc("GET /v1/models", a.admin(a.listModels))
	m.HandleFunc("PUT /v1/models/{id}", a.admin(a.updateModel))
	m.HandleFunc("POST /v1/chatgpt/connect", a.admin(a.startChatGPT))
	m.HandleFunc("GET /v1/chatgpt/credential-key", a.admin(a.getChatGPTKey))
	m.HandleFunc("POST /v1/chatgpt/credential-key", a.admin(a.setChatGPTKey))
	m.HandleFunc("GET /settings/chatgpt", a.chatGPTSettingsPage)
	m.HandleFunc("GET /settings/models", a.chatGPTSettingsPage)
	m.HandleFunc("GET /assets/chatgpt-settings.js", a.chatGPTSettingsScript)
	m.HandleFunc("GET /v1/chatgpt/connection", a.admin(a.getChatGPT))
	m.HandleFunc("DELETE /v1/chatgpt/connection", a.admin(a.disconnectChatGPT))
	m.HandleFunc("GET /v1/chatgpt/callback", a.finishChatGPT)
	m.HandleFunc("POST /v1/inference/{id}/responses", a.proxyInference)
	m.HandleFunc("POST /v1/inference/{id}/chat/completions", a.proxyInference)
	m.HandleFunc("/v1/git/{id}/{path...}", a.proxyGit)
	m.HandleFunc("POST /v1/projects/{id}/tasks", a.admin(a.createTask))
	m.HandleFunc("GET /v1/tasks/{id}", a.admin(a.getTask))
	m.HandleFunc("POST /v1/approvals", a.admin(a.createApproval))
	m.HandleFunc("GET /v1/approvals", a.admin(a.listApprovals))
	m.HandleFunc("GET /v1/jobs/{id}", a.admin(a.getJob))
	m.HandleFunc("POST /v1/jobs/{id}/publish", a.admin(a.publish))
	m.HandleFunc("POST /v1/jobs/{id}/reconcile", a.admin(a.reconcile))
	m.HandleFunc("POST /v1/events/forgejo", a.forgejoEvent)
	m.HandleFunc("POST /v1/workers", a.admin(a.createWorker))
	m.HandleFunc("POST /v1/workers/enroll", a.enrollWorker)
	m.HandleFunc("GET /v1/workers/{id}", a.admin(a.getWorker))
	m.HandleFunc("POST /v1/workers/{id}/{state}", a.admin(a.setWorkerState))
	m.HandleFunc("POST /v1/workers/{id}/rotate", a.admin(a.rotateWorker))
	m.HandleFunc("POST /v1/workers/{id}/claim", a.authenticatedWorker(a.claim))
	m.HandleFunc("POST /v1/attempts/{id}/heartbeat", a.authenticatedWorker(a.heartbeat))
	m.HandleFunc("POST /v1/attempts/{id}/complete", a.authenticatedWorker(a.complete))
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
