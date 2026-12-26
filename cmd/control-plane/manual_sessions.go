package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/spanditime/agent-platform/internal/worker/isolation"
)

type manualContextKey struct{}

type manualPrincipal struct {
	CredentialID string
	ProjectID    string
	Operator     string
}

func manualFromContext(r *http.Request) manualPrincipal {
	p, _ := r.Context().Value(manualContextKey{}).(manualPrincipal)
	return p
}

func (a *api) authenticatedManual(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") || len(auth) != len("Bearer ")+64 {
			writeError(w, 401, "unauthorized")
			return
		}
		hash := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
		var p manualPrincipal
		err := a.db.QueryRow(r.Context(), `SELECT id,project_id,name FROM manual_credentials WHERE token_hash=$1 AND state='active'`, hash[:]).Scan(&p.CredentialID, &p.ProjectID, &p.Operator)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, 401, "unauthorized")
			return
		}
		if err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		if p.Operator == "" {
			p.Operator = p.CredentialID
		}
		next(w, r.WithContext(context.WithValue(r.Context(), manualContextKey{}, p)))
	}
}

func (a *api) auditManual(ctx context.Context, credentialID, projectID, operator, action, target, outcome string) {
	id, err := randomID()
	if err != nil {
		return
	}
	_, _ = a.db.Exec(ctx, `INSERT INTO manual_audit(id,credential_id,project_id,operator,action,target,outcome) VALUES($1,$2,$3,$4,$5,$6,$7)`, id, nullString(credentialID), projectID, operator, action, target, outcome)
}

func nullString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func (a *api) createManualCredential(w http.ResponseWriter, r *http.Request) {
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
	var in struct {
		Name string `json:"name"`
	}
	if decodeOptionalJSON(w, r, &in) != nil || len(in.Name) > 200 {
		writeError(w, 400, "invalid_manual_credential")
		return
	}
	token, hash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	id, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	if _, err := a.db.Exec(r.Context(), `INSERT INTO manual_credentials(id,project_id,name,token_hash) VALUES($1,$2,$3,$4)`, id, projectID, strings.TrimSpace(in.Name), hash); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditManual(r.Context(), id, projectID, "admin", "credential.create", id, "ok")
	a.auditRequest(r, "manual.credential.create", projectID+":"+id)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"id": id, "projectId": projectID, "name": strings.TrimSpace(in.Name), "state": "active", "token": token})
}

func (a *api) listManualCredentials(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	rows, err := a.db.Query(r.Context(), `SELECT id,name,state,created_at,rotated_at,revoked_at FROM manual_credentials WHERE project_id=$1 ORDER BY created_at,id`, projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, name, state string
		var createdAt time.Time
		var rotatedAt, revokedAt *time.Time
		if rows.Scan(&id, &name, &state, &createdAt, &rotatedAt, &revokedAt) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"id": id, "projectId": projectID, "name": name, "state": state, "createdAt": createdAt, "rotatedAt": rotatedAt, "revokedAt": revokedAt})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

func (a *api) rotateManualCredential(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	token, hash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	var projectID string
	err = a.db.QueryRow(r.Context(), `UPDATE manual_credentials SET token_hash=$2,rotated_at=now() WHERE id=$1 AND state='active' RETURNING project_id`, id, hash).Scan(&projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "manual_credential_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditManual(r.Context(), id, projectID, "admin", "credential.rotate", id, "ok")
	a.auditRequest(r, "manual.credential.rotate", id)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": id, "projectId": projectID, "state": "active", "token": token})
}

func (a *api) revokeManualCredential(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var projectID string
	err := a.db.QueryRow(r.Context(), `UPDATE manual_credentials SET state='revoked',revoked_at=now(),token_hash=NULL WHERE id=$1 AND state='active' RETURNING project_id`, id).Scan(&projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "manual_credential_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditManual(r.Context(), id, projectID, "admin", "credential.revoke", id, "ok")
	a.auditRequest(r, "manual.credential.revoke", id)
	writeJSON(w, 200, map[string]any{"id": id, "projectId": projectID, "state": "revoked"})
}

func (a *api) sealManualSecret(projectID, value string) ([]byte, error) {
	key, err := a.credentialKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, []byte(value), []byte("agent-platform-manual-connection:"+projectID)), nil
}

func (a *api) openManualSecret(projectID string, sealed []byte) (string, error) {
	key, err := a.credentialKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errors.New("invalid manual connection secret")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte("agent-platform-manual-connection:"+projectID))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func (a *api) getManualConnection(w http.ResponseWriter, r *http.Request) {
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
	var mode, providerID, modelID string
	var updatedAt time.Time
	var hasForgejo bool
	err := a.db.QueryRow(r.Context(), `SELECT connection_mode,provider_id,model_id,forgejo_authorization_ciphertext IS NOT NULL,updated_at FROM project_manual_connections WHERE project_id=$1`, projectID).Scan(&mode, &providerID, &modelID, &hasForgejo, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		mode = "reuse"
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"projectId": projectID, "connectionMode": mode, "providerId": providerID, "modelId": modelID, "hasForgejoCredential": hasForgejo, "updatedAt": updatedAt})
}

func (a *api) putManualConnection(w http.ResponseWriter, r *http.Request) {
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
	var in struct {
		ConnectionMode       string `json:"connectionMode"`
		ProviderID           string `json:"providerId"`
		ModelID              string `json:"modelId"`
		ForgejoAuthorization string `json:"forgejoAuthorization"`
	}
	if readJSON(w, r, &in) != nil || (in.ConnectionMode != "reuse" && in.ConnectionMode != "separate") {
		writeError(w, 400, "invalid_manual_connection")
		return
	}
	providerID, modelID := "", ""
	if in.ConnectionMode == "separate" {
		if !identifier.MatchString(in.ProviderID) || !identifier.MatchString(in.ModelID) {
			writeError(w, 400, "invalid_manual_connection")
			return
		}
		var providerEnabled bool
		if in.ProviderID == "chatgpt" {
			providerEnabled = true
		} else if err := a.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM api_providers WHERE id=$1 AND enabled=true)`, in.ProviderID).Scan(&providerEnabled); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		var slugProvider string
		var modelEnabled bool
		err := a.db.QueryRow(r.Context(), `SELECT provider_id,enabled FROM model_catalog WHERE id=$1`, in.ModelID).Scan(&slugProvider, &modelEnabled)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (!modelEnabled || slugProvider != in.ProviderID) {
			writeError(w, 400, "invalid_manual_connection")
			return
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, 500, "storage_error")
			return
		}
		if !providerEnabled {
			writeError(w, 400, "invalid_manual_connection")
			return
		}
		providerID, modelID = in.ProviderID, in.ModelID
	}
	var sealed []byte
	if in.ForgejoAuthorization != "" {
		if len(in.ForgejoAuthorization) < 8 || len(in.ForgejoAuthorization) > 4096 {
			writeError(w, 400, "invalid_manual_connection")
			return
		}
		var err error
		sealed, err = a.sealManualSecret(projectID, in.ForgejoAuthorization)
		if err != nil {
			writeError(w, 503, "credential_key_unavailable")
			return
		}
	}
	if _, err := a.db.Exec(r.Context(), `INSERT INTO project_manual_connections(project_id,connection_mode,provider_id,model_id,forgejo_authorization_ciphertext,updated_at) VALUES($1,$2,$3,$4,$5,now()) ON CONFLICT(project_id) DO UPDATE SET connection_mode=EXCLUDED.connection_mode,provider_id=EXCLUDED.provider_id,model_id=EXCLUDED.model_id,forgejo_authorization_ciphertext=coalesce(EXCLUDED.forgejo_authorization_ciphertext,project_manual_connections.forgejo_authorization_ciphertext),updated_at=now()`, projectID, in.ConnectionMode, providerID, modelID, sealed); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditManual(r.Context(), "", projectID, "admin", "connection.update", in.ConnectionMode, "ok")
	a.auditRequest(r, "manual.connection.update", projectID)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"projectId": projectID, "connectionMode": in.ConnectionMode, "providerId": providerID, "modelId": modelID, "hasForgejoCredential": len(sealed) > 0})
}

func (a *api) resolveManualModel(ctx context.Context, projectID, workloadKind string) (string, string, string, error) {
	var mode, manualProvider, manualModel string
	err := a.db.QueryRow(ctx, `SELECT connection_mode,provider_id,model_id FROM project_manual_connections WHERE project_id=$1`, projectID).Scan(&mode, &manualProvider, &manualModel)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", err
	}
	if mode == "separate" && manualProvider != "" && manualModel != "" {
		var slug string
		if err := a.db.QueryRow(ctx, `SELECT model_slug FROM model_catalog WHERE id=$1 AND provider_id=$2 AND enabled=true`, manualModel, manualProvider).Scan(&slug); err != nil {
			return "", "", "", errors.New("manual model unavailable")
		}
		return manualProvider, manualModel, slug, nil
	}
	var modelID, slug, providerID string
	err = a.db.QueryRow(ctx, `SELECT m.model_id,c.model_slug,c.provider_id FROM project_model_mappings m JOIN model_catalog c ON c.id=m.model_id WHERE m.project_id=$1 AND m.workload_kind=$2 AND c.enabled=true`, projectID, workloadKind).Scan(&modelID, &slug, &providerID)
	if err != nil {
		return "", "", "", errors.New("no enabled compatible model for workload")
	}
	return providerID, modelID, slug, nil
}

func (a *api) resolveManualProfile(ctx context.Context, projectID, revision string) (isolation.Profile, error) {
	var repositoryURL string
	if err := a.db.QueryRow(ctx, `SELECT repository_url FROM projects WHERE id=$1`, projectID).Scan(&repositoryURL); err != nil {
		return isolation.Profile{}, err
	}
	raw, found, err := a.queueSrc().ReadFile(ctx, repositoryURL, "project.yaml", revision)
	if err != nil {
		return isolation.Profile{}, err
	}
	if !found {
		return isolation.Profile{}, errors.New("project manifest missing at revision")
	}
	return isolation.ParseProfile([]byte(raw))
}

type manualSessionRow struct {
	ID              string
	ProjectID       string
	CredentialID    *string
	Operator        string
	SourceRevision  string
	RoleID          string
	WorkloadKind    string
	ProviderID      string
	ModelID         string
	ModelSlug       string
	ProfileRevision string
	SandboxID       string
	State           string
	Title           string
	GrantRevision   string
	CleanupStatus   string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	TerminatedAt    *time.Time
}

func (s manualSessionRow) view() map[string]any {
	return map[string]any{
		"id": s.ID, "projectId": s.ProjectID, "operator": s.Operator, "sourceRevision": s.SourceRevision,
		"roleId": s.RoleID, "workloadKind": s.WorkloadKind, "providerId": s.ProviderID, "modelId": s.ModelID, "modelSlug": s.ModelSlug,
		"profileRevision": s.ProfileRevision, "sandboxId": s.SandboxID, "state": s.State, "title": s.Title,
		"grantRevision": s.GrantRevision, "cleanupStatus": s.CleanupStatus, "createdAt": s.CreatedAt, "updatedAt": s.UpdatedAt, "terminatedAt": s.TerminatedAt,
	}
}

func scanManualSession(row pgx.Row) (manualSessionRow, error) {
	var s manualSessionRow
	err := row.Scan(&s.ID, &s.ProjectID, &s.CredentialID, &s.Operator, &s.SourceRevision, &s.RoleID, &s.WorkloadKind, &s.ProviderID, &s.ModelID, &s.ModelSlug, &s.ProfileRevision, &s.SandboxID, &s.State, &s.Title, &s.GrantRevision, &s.CleanupStatus, &s.CreatedAt, &s.UpdatedAt, &s.TerminatedAt)
	return s, err
}

const manualSessionColumns = `id,project_id,credential_id,operator,source_revision,role_id,workload_kind,provider_id,model_id,model_slug,profile_revision,sandbox_id,state,title,grant_revision,cleanup_status,created_at,updated_at,terminated_at`

func (a *api) manualGrants(sessionID, inferenceToken, gitToken, repoPath string, expiresAt time.Time) map[string]any {
	listen := a.cfg.ListenAddr
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	if repoPath != "" && !strings.HasPrefix(repoPath, "/") {
		repoPath = "/" + repoPath
	}
	return map[string]any{
		"inferenceToken": inferenceToken,
		"inferenceURL":   "http://" + listen + "/v1/manual-inference/" + sessionID + "/chat/completions",
		"gitToken":       gitToken,
		"gitURL":         "http://" + listen + "/v1/manual-git/" + sessionID + repoPath,
		"gitBranch":      "manual/" + sessionID,
		"expiresAt":      expiresAt,
		"grantRevision":  "manual-v1",
	}
}

func (a *api) createManualSession(w http.ResponseWriter, r *http.Request) {
	principal := manualFromContext(r)
	projectID := r.PathValue("id")
	if projectID != principal.ProjectID {
		a.auditManual(r.Context(), principal.CredentialID, principal.ProjectID, principal.Operator, "session.create", projectID, "denied")
		writeError(w, 403, "wrong_project")
		return
	}
	var in struct {
		Revision     string `json:"revision"`
		RoleID       string `json:"roleId"`
		WorkloadKind string `json:"workloadKind"`
		Title        string `json:"title"`
	}
	if readJSON(w, r, &in) != nil || !commitID.MatchString(in.Revision) || len(in.Title) > 200 {
		writeError(w, 400, "invalid_manual_session")
		return
	}
	roleID := in.RoleID
	if roleID == "" {
		roleID = "developer"
	}
	workloadKind := in.WorkloadKind
	if workloadKind == "" {
		workloadKind = "development"
	}
	if workloadKind != "planning" && workloadKind != "development" && workloadKind != "bugfix" {
		writeError(w, 400, "invalid_manual_session")
		return
	}
	profile, err := a.resolveManualProfile(r.Context(), projectID, in.Revision)
	if err != nil {
		writeError(w, 422, "sandbox_profile_unavailable")
		return
	}
	providerID, modelID, modelSlug, err := a.resolveManualModel(r.Context(), projectID, workloadKind)
	if err != nil {
		writeError(w, 422, "manual_model_unavailable")
		return
	}
	id, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	token, hash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	gitToken, gitHash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	var repositoryURL string
	if err := a.db.QueryRow(r.Context(), `SELECT repository_url FROM projects WHERE id=$1`, projectID).Scan(&repositoryURL); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	expiresAt := time.Now().UTC().Add(time.Hour)
	if _, err := a.db.Exec(r.Context(), `INSERT INTO manual_sessions(id,project_id,credential_id,operator,source_revision,role_id,workload_kind,provider_id,model_id,model_slug,profile_revision,state,title,inference_token_hash,git_token_hash,inference_token_expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'created',$12,$13,$14,$15)`, id, projectID, principal.CredentialID, principal.Operator, in.Revision, roleID, workloadKind, providerID, modelID, modelSlug, profile.Revision, strings.TrimSpace(in.Title), hash, gitHash, expiresAt); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditManual(r.Context(), principal.CredentialID, projectID, principal.Operator, "session.create", id, "ok")
	session, err := scanManualSession(a.db.QueryRow(r.Context(), `SELECT `+manualSessionColumns+` FROM manual_sessions WHERE id=$1`, id))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"session": session.view(), "profile": profile, "grants": a.manualGrants(id, token, gitToken, repositoryPath(repositoryURL), expiresAt)})
}

func (a *api) listManualSessions(w http.ResponseWriter, r *http.Request) {
	principal := manualFromContext(r)
	projectID := r.PathValue("id")
	if projectID != principal.ProjectID {
		writeError(w, 403, "wrong_project")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+manualSessionColumns+` FROM manual_sessions WHERE project_id=$1 ORDER BY created_at,id`, projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		session, err := scanManualSession(rows)
		if err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, session.view())
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

func (a *api) loadManualSessionForPrincipal(r *http.Request, w http.ResponseWriter) (manualSessionRow, bool) {
	principal := manualFromContext(r)
	session, err := scanManualSession(a.db.QueryRow(r.Context(), `SELECT `+manualSessionColumns+` FROM manual_sessions WHERE id=$1`, r.PathValue("id")))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "manual_session_not_found")
		return session, false
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return session, false
	}
	if session.ProjectID != principal.ProjectID {
		a.auditManual(r.Context(), principal.CredentialID, principal.ProjectID, principal.Operator, "session.access", session.ID, "denied")
		writeError(w, 403, "wrong_project")
		return session, false
	}
	return session, true
}

func (a *api) inspectManualSession(w http.ResponseWriter, r *http.Request) {
	session, ok := a.loadManualSessionForPrincipal(r, w)
	if !ok {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id,kind,message,redacted_payload,created_at FROM manual_session_events WHERE session_id=$1 ORDER BY created_at,id`, session.ID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	events := []map[string]any{}
	for rows.Next() {
		var id, kind, message string
		var payload []byte
		var createdAt time.Time
		if rows.Scan(&id, &kind, &message, &payload, &createdAt) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		events = append(events, map[string]any{"id": id, "kind": kind, "message": message, "payload": json.RawMessage(payload), "createdAt": createdAt})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"session": session.view(), "events": events})
}

func (a *api) resumeManualSession(w http.ResponseWriter, r *http.Request) {
	principal := manualFromContext(r)
	session, ok := a.loadManualSessionForPrincipal(r, w)
	if !ok {
		return
	}
	if session.State == "terminated" || session.State == "failed" {
		writeError(w, 409, "manual_session_terminated")
		return
	}
	var in struct {
		SandboxID string `json:"sandboxId"`
	}
	if decodeOptionalJSON(w, r, &in) != nil || len(in.SandboxID) > 200 {
		writeError(w, 400, "invalid_manual_session")
		return
	}
	token, hash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	gitToken, gitHash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	var repositoryURL string
	if err := a.db.QueryRow(r.Context(), `SELECT repository_url FROM projects WHERE id=$1`, session.ProjectID).Scan(&repositoryURL); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	expiresAt := time.Now().UTC().Add(time.Hour)
	sandboxID := session.SandboxID
	if in.SandboxID != "" {
		sandboxID = in.SandboxID
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE manual_sessions SET state='resumed',sandbox_id=$2,inference_token_hash=$3,git_token_hash=$4,inference_token_expires_at=$5,updated_at=now() WHERE id=$1`, session.ID, sandboxID, hash, gitHash, expiresAt); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err := a.db.Exec(r.Context(), `INSERT INTO manual_session_events(id,session_id,kind,message) VALUES($1,$2,'resumed','session resumed')`, mustRandomID(), session.ID); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditManual(r.Context(), principal.CredentialID, principal.ProjectID, principal.Operator, "session.resume", session.ID, "ok")
	updated, err := scanManualSession(a.db.QueryRow(r.Context(), `SELECT `+manualSessionColumns+` FROM manual_sessions WHERE id=$1`, session.ID))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"session": updated.view(), "grants": a.manualGrants(session.ID, token, gitToken, repositoryPath(repositoryURL), expiresAt)})
}

func (a *api) stopManualSession(w http.ResponseWriter, r *http.Request) {
	principal := manualFromContext(r)
	session, ok := a.loadManualSessionForPrincipal(r, w)
	if !ok {
		return
	}
	var in struct {
		CleanupStatus string `json:"cleanupStatus"`
	}
	if decodeOptionalJSON(w, r, &in) != nil || len(in.CleanupStatus) > 200 {
		writeError(w, 400, "invalid_manual_session")
		return
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE manual_sessions SET state='terminated',terminated_at=coalesce(terminated_at,now()),cleanup_status=$2,inference_token_hash=NULL,git_token_hash=NULL,updated_at=now() WHERE id=$1`, session.ID, strings.TrimSpace(in.CleanupStatus)); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err := a.db.Exec(r.Context(), `INSERT INTO manual_session_events(id,session_id,kind,message) VALUES($1,$2,'terminated',$3)`, mustRandomID(), session.ID, strings.TrimSpace(in.CleanupStatus)); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditManual(r.Context(), principal.CredentialID, principal.ProjectID, principal.Operator, "session.terminate", session.ID, "ok")
	updated, err := scanManualSession(a.db.QueryRow(r.Context(), `SELECT `+manualSessionColumns+` FROM manual_sessions WHERE id=$1`, session.ID))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"session": updated.view()})
}

func mustRandomID() string {
	id, err := randomID()
	if err != nil {
		return "manual-event"
	}
	return id
}

func (a *api) reportManualSessionEvent(w http.ResponseWriter, r *http.Request) {
	principal := manualFromContext(r)
	session, ok := a.loadManualSessionForPrincipal(r, w)
	if !ok {
		return
	}
	var in struct {
		Kind       string         `json:"kind"`
		Message    string         `json:"message"`
		SandboxID  string         `json:"sandboxId"`
		Result     map[string]any `json:"result"`
		Transition string         `json:"transition"`
	}
	if readJSON(w, r, &in) != nil || !identifier.MatchString(in.Kind) || len(in.Message) > 2000 || len(in.SandboxID) > 200 {
		writeError(w, 400, "invalid_manual_event")
		return
	}
	if in.SandboxID != "" {
		if _, err := a.db.Exec(r.Context(), `UPDATE manual_sessions SET sandbox_id=$2,updated_at=now() WHERE id=$1`, session.ID, in.SandboxID); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
	}
	if in.Transition != "" {
		switch in.Transition {
		case "running", "paused", "resumed", "failed":
			if session.State == "terminated" {
				writeError(w, 409, "manual_session_terminated")
				return
			}
			if _, err := a.db.Exec(r.Context(), `UPDATE manual_sessions SET state=$2,updated_at=now() WHERE id=$1`, session.ID, in.Transition); err != nil {
				writeError(w, 500, "storage_error")
				return
			}
		default:
			writeError(w, 400, "invalid_manual_event")
			return
		}
	}
	payload := []byte(`{}`)
	if in.Result != nil {
		// Only bounded, non-secret summary fields are persisted for manual sessions.
		safe := map[string]any{}
		for _, key := range []string{"exitStatus", "changedFiles", "sandboxId", "state"} {
			if value, ok := in.Result[key]; ok {
				safe[key] = value
			}
		}
		if data, err := json.Marshal(safe); err == nil {
			payload = data
		}
	}
	if _, err := a.db.Exec(r.Context(), `INSERT INTO manual_session_events(id,session_id,kind,message,redacted_payload) VALUES($1,$2,$3,$4,$5)`, mustRandomID(), session.ID, in.Kind, in.Message, payload); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditManual(r.Context(), principal.CredentialID, principal.ProjectID, principal.Operator, "session.event", session.ID+":"+in.Kind, "ok")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"recorded": true, "manualEvidenceOnly": true})
}

func (a *api) proxyManualInference(w http.ResponseWriter, r *http.Request) {
	listen := a.cfg.ListenAddr
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil || host != "127.0.0.1" {
		writeError(w, 503, "fixture_loopback_required")
		return
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || len(auth) != len("Bearer ")+64 {
		writeError(w, 401, "unauthorized")
		return
	}
	hash := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
	var providerID, modelSlug string
	err = a.db.QueryRow(r.Context(), `SELECT provider_id,model_slug FROM manual_sessions WHERE id=$1 AND inference_token_hash=$2 AND inference_token_expires_at>now() AND state NOT IN ('terminated','failed')`, r.PathValue("id"), hash[:]).Scan(&providerID, &modelSlug)
	if err != nil {
		writeError(w, 403, "manual_inference_grant_unavailable")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 2<<20+1))
	if err != nil || len(data) > 2<<20 {
		writeError(w, 413, "inference_request_too_large")
		return
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(data, &body) != nil || body == nil {
		writeError(w, 400, "invalid_inference_request")
		return
	}
	modelJSON, _ := json.Marshal(modelSlug)
	body["model"] = modelJSON
	body["stream"] = json.RawMessage("true")
	delete(body, "store")
	data, err = json.Marshal(body)
	if err != nil {
		writeError(w, 400, "invalid_inference_request")
		return
	}
	upstreamURL, accessToken, err := a.apiProviderCredential(r.Context(), providerID, 0)
	if err != nil {
		writeError(w, 503, "provider_connection_unavailable")
		return
	}
	upstreamURL = strings.TrimSuffix(upstreamURL, "/responses") + "/chat/completions"
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, upstreamURL, bytes.NewReader(data))
	if err != nil {
		writeError(w, 500, "inference_proxy_error")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := a.oauthHTTP.Do(req)
	if err != nil {
		writeError(w, 502, "inference_upstream_unavailable")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeError(w, 502, "inference_upstream_error")
		return
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		writeError(w, 502, "invalid_upstream_stream")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	flusher, ok := w.(http.Flusher)
	if !ok {
		_, _ = io.Copy(w, resp.Body)
		return
	}
	buffer := make([]byte, 16*1024)
	for {
		n, readErr := resp.Body.Read(buffer)
		if n > 0 {
			if _, err = w.Write(buffer[:n]); err != nil {
				return
			}
			flusher.Flush()
		}
		if readErr != nil {
			return
		}
	}
}
