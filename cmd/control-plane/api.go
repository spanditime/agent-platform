package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
	"github.com/spanditime/agent-platform/internal/domain/projectbot"
)

type api struct {
	db           *pgxpool.Pool
	cfg          config.ControlPlane
	oauthMu      sync.Mutex
	oauthPending map[string]oauthPending
	oauthHTTP    *http.Client
	queueSource  queueSource
}

func newAPI(db *pgxpool.Pool, cfg config.ControlPlane) http.Handler {
	return newAPIWithQueueSource(db, cfg, nil)
}

func newAPIWithQueueSource(db *pgxpool.Pool, cfg config.ControlPlane, source queueSource) http.Handler {
	a := &api{db: db, cfg: cfg, oauthPending: map[string]oauthPending{}, oauthHTTP: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, queueSource: source}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "alive"}) })
	m.HandleFunc("GET /readyz", a.ready)
	m.HandleFunc("GET /v1/bootstrap/status", a.bootstrapStatus)
	m.HandleFunc("POST /v1/bootstrap", a.completeBootstrap)
	m.HandleFunc("POST /v1/admin/sign-in", a.signIn)
	m.HandleFunc("GET /v1/admin/session", a.admin(a.sessionStatus))
	m.HandleFunc("POST /v1/admin/sign-out", a.admin(a.signOut))
	m.HandleFunc("POST /v1/admin/reauth", a.admin(a.reauthenticate))
	m.HandleFunc("POST /v1/admin/password", a.admin(a.changePassword))
	m.HandleFunc("GET /v1/setup-status", a.admin(a.setupStatus))
	m.HandleFunc("GET /console", a.consolePage)
	m.HandleFunc("GET /assets/console.js", a.consoleScript)
	m.HandleFunc("POST /v1/projects", a.admin(a.createProject))
	m.HandleFunc("GET /v1/projects", a.admin(a.listProjects))
	m.HandleFunc("GET /v1/projects/{id}", a.admin(a.getProject))
	m.HandleFunc("PUT /v1/projects/{id}/models/{kind}", a.admin(a.setProjectModel))
	m.HandleFunc("GET /v1/projects/{id}/models", a.admin(a.listProjectModels))
	m.HandleFunc("POST /v1/models", a.admin(a.createModel))
	m.HandleFunc("POST /v1/providers", a.adminSensitive(a.createAPIProvider))
	m.HandleFunc("GET /v1/providers", a.admin(a.listAPIProviders))
	m.HandleFunc("PUT /v1/providers/{id}", a.adminSensitive(a.updateAPIProvider))
	m.HandleFunc("GET /v1/models", a.admin(a.listModels))
	m.HandleFunc("PUT /v1/models/{id}", a.admin(a.updateModel))
	m.HandleFunc("GET /v1/issues", a.admin(a.listIssues))
	m.HandleFunc("GET /v1/issues/{id}", a.admin(a.getIssue))
	m.HandleFunc("POST /v1/issues/{id}/resolve", a.admin(a.resolveIssue))
	m.HandleFunc("POST /v1/chatgpt/connect", a.admin(a.startChatGPT))
	m.HandleFunc("GET /v1/chatgpt/credential-key", a.admin(a.getChatGPTKey))
	m.HandleFunc("POST /v1/chatgpt/credential-key", a.adminSensitive(a.setChatGPTKey))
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
	m.HandleFunc("POST /v1/projects/{id}/scan", a.admin(a.scanChanges))
	m.HandleFunc("GET /v1/projects/{id}/queue", a.admin(a.getQueue))
	m.HandleFunc("POST /v1/projects/{id}/queue/dispatch", a.admin(a.dispatchQueue))
	m.HandleFunc("POST /v1/queue/dispatch", a.admin(a.dispatchAllProjects))
	m.HandleFunc("GET /v1/projects/{id}/scheduling", a.admin(a.getSchedulingPolicies))
	m.HandleFunc("PUT /v1/projects/{id}/scheduling", a.adminSensitive(a.putProjectSchedulingPolicy))
	m.HandleFunc("GET /v1/scheduling/global", a.admin(a.getSchedulingPolicies))
	m.HandleFunc("PUT /v1/scheduling/global", a.adminSensitive(a.putGlobalSchedulingPolicy))
	m.HandleFunc("POST /v1/jobs/{id}/cancel", a.adminSensitive(a.cancelJobHandler))
	m.HandleFunc("POST /v1/attempts/{id}/cancel", a.adminSensitive(a.cancelAttemptHandler))
	m.HandleFunc("POST /v1/projects/{id}/manual-credentials", a.adminSensitive(a.createManualCredential))
	m.HandleFunc("GET /v1/projects/{id}/manual-credentials", a.admin(a.listManualCredentials))
	m.HandleFunc("POST /v1/manual-credentials/{id}/rotate", a.adminSensitive(a.rotateManualCredential))
	m.HandleFunc("POST /v1/manual-credentials/{id}/revoke", a.adminSensitive(a.revokeManualCredential))
	m.HandleFunc("GET /v1/projects/{id}/manual-connection", a.admin(a.getManualConnection))
	m.HandleFunc("PUT /v1/projects/{id}/manual-connection", a.adminSensitive(a.putManualConnection))
	m.HandleFunc("POST /v1/projects/{id}/manual-sessions", a.authenticatedManual(a.createManualSession))
	m.HandleFunc("GET /v1/projects/{id}/manual-sessions", a.authenticatedManual(a.listManualSessions))
	m.HandleFunc("GET /v1/manual-sessions/{id}", a.authenticatedManual(a.inspectManualSession))
	m.HandleFunc("POST /v1/manual-sessions/{id}/resume", a.authenticatedManual(a.resumeManualSession))
	m.HandleFunc("POST /v1/manual-sessions/{id}/stop", a.authenticatedManual(a.stopManualSession))
	m.HandleFunc("POST /v1/manual-sessions/{id}/events", a.authenticatedManual(a.reportManualSessionEvent))
	m.HandleFunc("POST /v1/manual-inference/{id}/chat/completions", a.proxyManualInference)
	m.HandleFunc("/v1/manual-git/{id}/{path...}", a.proxyManualGit)
	m.HandleFunc("GET /v1/projects/{id}/blockers", a.admin(a.listBlockers))
	m.HandleFunc("POST /v1/projects/{id}/blockers/{blockerId}/resolve", a.admin(a.resolveBlocker))
	m.HandleFunc("POST /v1/approvals", a.admin(a.createApproval))
	m.HandleFunc("GET /v1/approvals", a.admin(a.listApprovals))
	m.HandleFunc("GET /v1/jobs/{id}", a.admin(a.getJob))
	m.HandleFunc("POST /v1/jobs/{id}/publish", a.admin(a.publish))
	m.HandleFunc("POST /v1/jobs/{id}/reconcile", a.admin(a.reconcile))
	m.HandleFunc("POST /v1/jobs/{id}/merge", a.adminSensitive(a.mergeJob))
	m.HandleFunc("POST /v1/events/forgejo", a.forgejoEvent)
	m.HandleFunc("POST /v1/workers", a.adminSensitive(a.createWorker))
	m.HandleFunc("GET /v1/workers", a.admin(a.listWorkers))
	m.HandleFunc("GET /v1/workers/{id}", a.admin(a.getWorker))
	m.HandleFunc("POST /v1/workers/{id}/register", a.authenticatedWorker(a.registerWorker))
	m.HandleFunc("GET /v1/workers/{id}/state", a.authenticatedWorker(a.getWorkerState))
	m.HandleFunc("POST /v1/workers/{id}/{state}", a.admin(a.setWorkerState))
	m.HandleFunc("POST /v1/workers/{id}/rotate", a.admin(a.rotateWorker))
	m.HandleFunc("POST /v1/workers/{id}/health", a.authenticatedWorker(a.reportWorkerHealth))
	m.HandleFunc("POST /v1/workers/{id}/sandbox-login", a.adminSensitive(a.requestSandboxLogin))
	m.HandleFunc("GET /v1/workers/{id}/sandbox-login", a.admin(a.getSandboxLogin))
	m.HandleFunc("GET /v1/workers/{id}/sandbox-login/pending", a.authenticatedWorker(a.pendingSandboxLogin))
	m.HandleFunc("POST /v1/workers/{id}/sandbox-login/{loginId}/update", a.authenticatedWorker(a.updateSandboxLogin))
	m.HandleFunc("POST /v1/workers/{id}/claim", a.authenticatedWorker(a.claim))
	m.HandleFunc("POST /v1/attempts/{id}/heartbeat", a.authenticatedWorker(a.heartbeat))
	m.HandleFunc("POST /v1/attempts/{id}/complete", a.authenticatedWorker(a.complete))
	m.HandleFunc("POST /v1/bots", a.adminSensitive(a.createBot))
	m.HandleFunc("GET /v1/bots", a.admin(a.listBots))
	m.HandleFunc("GET /v1/bots/{id}", a.admin(a.getBot))
	m.HandleFunc("GET /v1/bots/{id}/audit", a.admin(a.listBotAudit))
	m.HandleFunc("POST /v1/bots/{id}/rotate", a.adminSensitive(a.rotateBot))
	m.HandleFunc("POST /v1/bots/{id}/revoke", a.adminSensitive(a.revokeBot))
	m.HandleFunc("POST /v1/projects/{id}/bot/requests", a.botAuth(projectbot.ScopeRequestCreate, a.botCreateRequest))
	m.HandleFunc("POST /v1/projects/{id}/bot/push-grants", a.botAuth(projectbot.ScopeBranchPush, a.botCreatePushGrant))
	m.HandleFunc("POST /v1/projects/{id}/bot/comments", a.botAuth(projectbot.ScopeCommentWrite, a.botCreateComment))
	m.HandleFunc("GET /v1/projects/{id}/bot/pulls/{number}", a.botAuth(projectbot.ScopeReviewRead, a.botReadPull))
	m.HandleFunc("POST /v1/projects/{id}/secrets", a.adminSensitive(a.createSecret))
	m.HandleFunc("GET /v1/projects/{id}/secrets", a.admin(a.listSecrets))
	m.HandleFunc("GET /v1/projects/{id}/secrets/{name}", a.admin(a.getSecret))
	m.HandleFunc("POST /v1/projects/{id}/secrets/{name}/rotate", a.adminSensitive(a.rotateSecret))
	m.HandleFunc("POST /v1/projects/{id}/secrets/{name}/revoke", a.adminSensitive(a.revokeSecret))
	m.HandleFunc("GET /v1/projects/{id}/secret-references", a.admin(a.listSecretReferences))
	m.HandleFunc("GET /v1/projects/{id}/secret-grants", a.admin(a.listSecretGrants))
	m.HandleFunc("POST /v1/attempts/{id}/secret-grants", a.authenticatedWorker(a.createSecretGrant))
	m.HandleFunc("POST /v1/secret-grants/{id}/redeem", a.redeemSecretGrant)
	m.HandleFunc("/v1/bot-git/{grant}/{path...}", a.botGitProxy)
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
	return func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "" {
			token := strings.TrimPrefix(auth, "Bearer ")
			if a.cfg.AdminToken == "" || !strings.HasPrefix(auth, "Bearer ") || subtle.ConstantTimeCompare([]byte(token), []byte(a.cfg.AdminToken)) != 1 {
				writeError(w, 401, "unauthorized")
				return
			}
			p := adminPrincipal{Username: "legacy-admin", Legacy: true}
			next(w, r.WithContext(context.WithValue(r.Context(), adminContextKey{}, p)))
			return
		}
		cookie, err := r.Cookie(adminSessionCookie)
		if err != nil || cookie.Value == "" {
			writeError(w, 401, "unauthorized")
			return
		}
		rawHash := sessionHash(cookie.Value)
		var p adminPrincipal
		var csrfHash []byte
		err = a.db.QueryRow(r.Context(), `SELECT s.id,s.user_id,u.username,s.csrf_secret_hash,s.last_reauth_at,u.must_change_password FROM admin_sessions s JOIN admin_users u ON u.id=s.user_id WHERE s.session_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND u.disabled=false`, rawHash).Scan(&p.SessionID, &p.UserID, &p.Username, &csrfHash, &p.LastReauthAt, &p.MustChangePassword)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, 401, "unauthorized")
			return
		}
		if err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		p.SessionHash = rawHash
		p.CSRFToken = csrfTokenForSession(cookie.Value)
		stateChanging := r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete
		if stateChanging {
			provided := r.Header.Get("X-CSRF-Token")
			if provided == "" || subtle.ConstantTimeCompare(hashBytes(provided), csrfHash) != 1 {
				writeError(w, 403, "csrf_required")
				return
			}
		}
		if p.MustChangePassword && !(r.Method == http.MethodGet && r.URL.Path == "/v1/admin/session") &&
			!(r.Method == http.MethodPost && (r.URL.Path == "/v1/admin/sign-out" || r.URL.Path == "/v1/admin/reauth" || r.URL.Path == "/v1/admin/password")) {
			writeError(w, 403, "password_change_required")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), adminContextKey{}, p)))
	}
}

func (a *api) adminSensitive(next http.HandlerFunc) http.HandlerFunc {
	return a.admin(func(w http.ResponseWriter, r *http.Request) {
		if !a.requireRecentAuth(w, r) {
			return
		}
		next(w, r)
	})
}

func (a *api) requireRecentAuth(w http.ResponseWriter, r *http.Request) bool {
	p := adminFromContext(r)
	if p.Legacy {
		return true
	}
	if p.Username == "" {
		writeError(w, 401, "unauthorized")
		return false
	}
	if time.Since(p.LastReauthAt) > adminReauthWindow {
		writeError(w, 403, "reauthentication_required")
		return false
	}
	return true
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
