package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/spanditime/agent-platform/internal/adapters/vault"
	"github.com/spanditime/agent-platform/internal/domain/projectsecret"
)

func (a *api) secretBackend() string {
	if a.cfg.SecretBackend == "" {
		return projectsecret.BackendLocal
	}
	return a.cfg.SecretBackend
}

func (a *api) vaultClient() vault.Client {
	return vault.Client{Addr: a.cfg.VaultAddr, Token: a.cfg.VaultToken, Mount: a.cfg.VaultMount, Prefix: a.cfg.VaultPathPrefix}
}

func secretAssociatedData(secretID string, version int) []byte {
	return []byte(fmt.Sprintf("agent-platform-secret-v1:%s:%d", secretID, version))
}

func (a *api) sealSecretValue(secretID string, version int, value string) ([]byte, error) {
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
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, []byte(value), secretAssociatedData(secretID, version)), nil
}

func (a *api) openSecretValue(secretID string, version int, sealed []byte) (string, error) {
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
		return "", errors.New("invalid secret ciphertext")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], secretAssociatedData(secretID, version))
	if err != nil {
		return "", errors.New("invalid secret ciphertext")
	}
	return string(plain), nil
}

func (a *api) secretAudit(ctx context.Context, eventKey, secretID, projectID, environment, name string, version *int, jobID, attemptID, grantID, actor, action, target, outcome string) {
	if a.db == nil {
		return
	}
	if len(target) > 512 {
		target = target[:512]
	}
	var key any
	if eventKey != "" {
		key = eventKey
	}
	var secret, project any
	if secretID != "" {
		secret = secretID
	}
	if projectID != "" {
		project = projectID
	}
	var versionValue any
	if version != nil {
		versionValue = *version
	}
	_, _ = a.db.Exec(ctx, `INSERT INTO secret_audit(event_key,secret_id,project_id,environment,secret_name,version,job_id,attempt_id,grant_id,actor,action,target,outcome) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT (event_key) DO NOTHING`, key, secret, project, environment, name, versionValue, nilIfEmpty(jobID), nilIfEmpty(attemptID), nilIfEmpty(grantID), nilIfEmpty(actor), action, target, outcome)
}

func secretBackendError(w http.ResponseWriter, err error) {
	if errors.Is(err, vault.ErrVersionMismatch) {
		writeError(w, 409, "secret_backend_version_mismatch")
		return
	}
	writeError(w, 503, "secret_backend_unavailable")
}

func (a *api) projectExists(ctx context.Context, projectID string) (bool, error) {
	var exists bool
	err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)`, projectID).Scan(&exists)
	return exists, err
}

func (a *api) createSecret(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	var in struct {
		Name        string `json:"name"`
		Environment string `json:"environment"`
		Value       string `json:"value"`
	}
	if readJSON(w, r, &in) != nil || projectsecret.ValidateName(in.Name) != nil || len(in.Value) == 0 || len(in.Value) > 65536 {
		writeError(w, 400, "invalid_secret")
		return
	}
	environment, err := projectsecret.NormalizeEnvironment(in.Environment)
	if err != nil {
		writeError(w, 400, "invalid_secret_environment")
		return
	}
	exists, err := a.projectExists(r.Context(), projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !exists {
		writeError(w, 404, "project_not_found")
		return
	}
	secretID, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	versionID, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	scopeID, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	backend := a.secretBackend()
	var ciphertext []byte
	var externalRef *string
	if backend == projectsecret.BackendLocal {
		ciphertext, err = a.sealSecretValue(secretID, 1, in.Value)
		if err != nil {
			writeError(w, 503, "credential_key_unavailable")
			return
		}
	} else if backend != projectsecret.BackendVault {
		writeError(w, 503, "secret_backend_unavailable")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	if err = tx.QueryRow(r.Context(), `INSERT INTO secret_scopes(id,project_id,environment) VALUES($1,$2,$3) ON CONFLICT (project_id,environment) DO UPDATE SET project_id=secret_scopes.project_id RETURNING id`, scopeID, projectID, environment).Scan(&scopeID); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var createdAt, updatedAt time.Time
	err = tx.QueryRow(r.Context(), `INSERT INTO secrets(id,scope_id,project_id,environment,name,state,latest_version) VALUES($1,$2,$3,$4,$5,'active',0) RETURNING created_at,updated_at`, secretID, scopeID, projectID, environment, in.Name).Scan(&createdAt, &updatedAt)
	if conflict(err) {
		writeError(w, 409, "secret_exists")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if backend == projectsecret.BackendVault {
		client := a.vaultClient()
		version, writeErr := client.Write(r.Context(), projectID, environment, in.Name, in.Value)
		if writeErr != nil {
			secretBackendError(w, writeErr)
			return
		}
		if version != 1 {
			writeError(w, 409, "secret_backend_version_mismatch")
			return
		}
		path := client.Path(projectID, environment, in.Name)
		externalRef = &path
	}
	if _, err = tx.Exec(r.Context(), `INSERT INTO secret_versions(id,secret_id,version,backend,ciphertext,external_ref) VALUES($1,$2,1,$3,$4,$5)`, versionID, secretID, backend, ciphertext, externalRef); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err = tx.Exec(r.Context(), `UPDATE secrets SET latest_version=1,updated_at=now() WHERE id=$1`, secretID); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	actor := adminFromContext(r).Username
	a.auditRequest(r, "secret.create", projectID+"/"+environment+"/"+in.Name)
	version := 1
	a.secretAudit(r.Context(), "secret.create:"+secretID+":1", secretID, projectID, environment, in.Name, &version, "", "", "", actor, "secret.create", in.Name+"@v1", "allowed")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"id": secretID, "projectId": projectID, "environment": environment, "name": in.Name, "state": "active", "latestVersion": 1, "backend": backend, "createdAt": createdAt, "updatedAt": updatedAt})
}

func (a *api) listSecrets(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	exists, err := a.projectExists(r.Context(), projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !exists {
		writeError(w, 404, "project_not_found")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT s.id,s.project_id,s.environment,s.name,s.state,s.latest_version,s.created_at,s.updated_at,coalesce((SELECT v.backend FROM secret_versions v WHERE v.secret_id=s.id ORDER BY v.version DESC LIMIT 1),''),(SELECT max(v.last_used_at) FROM secret_versions v WHERE v.secret_id=s.id) FROM secrets s WHERE s.project_id=$1 ORDER BY s.environment,s.name`, projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, project, environment, name, state, backend string
		var latest int
		var createdAt, updatedAt time.Time
		var lastUsed *time.Time
		if rows.Scan(&id, &project, &environment, &name, &state, &latest, &createdAt, &updatedAt, &backend, &lastUsed) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"id": id, "projectId": project, "environment": environment, "name": name, "state": state, "latestVersion": latest, "backend": backend, "createdAt": createdAt, "updatedAt": updatedAt, "lastUsedAt": lastUsed})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

func (a *api) getSecret(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	name := r.PathValue("name")
	if projectsecret.ValidateName(name) != nil {
		writeError(w, 400, "invalid_secret")
		return
	}
	environment, err := projectsecret.NormalizeEnvironment(r.URL.Query().Get("environment"))
	if err != nil {
		writeError(w, 400, "invalid_secret_environment")
		return
	}
	var id, state, backend string
	var latest int
	var createdAt, updatedAt time.Time
	var lastUsed *time.Time
	err = a.db.QueryRow(r.Context(), `SELECT s.id,s.state,s.latest_version,s.created_at,s.updated_at,coalesce((SELECT v.backend FROM secret_versions v WHERE v.secret_id=s.id ORDER BY v.version DESC LIMIT 1),''),(SELECT max(v.last_used_at) FROM secret_versions v WHERE v.secret_id=s.id) FROM secrets s WHERE s.project_id=$1 AND s.environment=$2 AND s.name=$3`, projectID, environment, name).Scan(&id, &state, &latest, &createdAt, &updatedAt, &backend, &lastUsed)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "secret_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT version,backend,created_at,revoked_at,last_used_at FROM secret_versions WHERE secret_id=$1 ORDER BY version`, id)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	versions := []map[string]any{}
	for rows.Next() {
		var version int
		var versionBackend string
		var versionCreated time.Time
		var revokedAt, versionLastUsed *time.Time
		if rows.Scan(&version, &versionBackend, &versionCreated, &revokedAt, &versionLastUsed) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		versions = append(versions, map[string]any{"version": version, "backend": versionBackend, "createdAt": versionCreated, "revokedAt": revokedAt, "lastUsedAt": versionLastUsed})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": id, "projectId": projectID, "environment": environment, "name": name, "state": state, "latestVersion": latest, "backend": backend, "createdAt": createdAt, "updatedAt": updatedAt, "lastUsedAt": lastUsed, "versions": versions})
}

func (a *api) rotateSecret(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	name := r.PathValue("name")
	var in struct {
		Environment string `json:"environment"`
		Value       string `json:"value"`
	}
	if readJSON(w, r, &in) != nil || projectsecret.ValidateName(name) != nil || len(in.Value) == 0 || len(in.Value) > 65536 {
		writeError(w, 400, "invalid_secret")
		return
	}
	environment, err := projectsecret.NormalizeEnvironment(in.Environment)
	if err != nil {
		writeError(w, 400, "invalid_secret_environment")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	var secretID, state string
	var latest int
	err = tx.QueryRow(r.Context(), `SELECT id,state,latest_version FROM secrets WHERE project_id=$1 AND environment=$2 AND name=$3 FOR UPDATE`, projectID, environment, name).Scan(&secretID, &state, &latest)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "secret_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if state != "active" {
		writeError(w, 409, "secret_disabled")
		return
	}
	nextVersion := latest + 1
	versionID, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	backend := a.secretBackend()
	var ciphertext []byte
	var externalRef *string
	if backend == projectsecret.BackendLocal {
		ciphertext, err = a.sealSecretValue(secretID, nextVersion, in.Value)
		if err != nil {
			writeError(w, 503, "credential_key_unavailable")
			return
		}
	} else if backend == projectsecret.BackendVault {
		client := a.vaultClient()
		version, writeErr := client.Write(r.Context(), projectID, environment, name, in.Value)
		if writeErr != nil {
			secretBackendError(w, writeErr)
			return
		}
		if version != nextVersion {
			writeError(w, 409, "secret_backend_version_mismatch")
			return
		}
		path := client.Path(projectID, environment, name)
		externalRef = &path
	} else {
		writeError(w, 503, "secret_backend_unavailable")
		return
	}
	if _, err = tx.Exec(r.Context(), `INSERT INTO secret_versions(id,secret_id,version,backend,ciphertext,external_ref) VALUES($1,$2,$3,$4,$5,$6)`, versionID, secretID, nextVersion, backend, ciphertext, externalRef); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err = tx.Exec(r.Context(), `UPDATE secrets SET latest_version=$2,updated_at=now() WHERE id=$1`, secretID, nextVersion); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	actor := adminFromContext(r).Username
	a.auditRequest(r, "secret.rotate", projectID+"/"+environment+"/"+name)
	a.secretAudit(r.Context(), fmt.Sprintf("secret.rotate:%s:%d", secretID, nextVersion), secretID, projectID, environment, name, &nextVersion, "", "", "", actor, "secret.rotate", fmt.Sprintf("%s@v%d", name, nextVersion), "allowed")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": secretID, "projectId": projectID, "environment": environment, "name": name, "state": state, "latestVersion": nextVersion, "backend": backend})
}

func (a *api) revokeSecret(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	name := r.PathValue("name")
	var in struct {
		Environment string `json:"environment"`
		Version     int    `json:"version"`
	}
	if readJSON(w, r, &in) != nil || projectsecret.ValidateName(name) != nil || in.Version < 0 {
		writeError(w, 400, "invalid_secret")
		return
	}
	environment, err := projectsecret.NormalizeEnvironment(in.Environment)
	if err != nil {
		writeError(w, 400, "invalid_secret_environment")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	var secretID, state string
	var latest int
	err = tx.QueryRow(r.Context(), `SELECT id,state,latest_version FROM secrets WHERE project_id=$1 AND environment=$2 AND name=$3 FOR UPDATE`, projectID, environment, name).Scan(&secretID, &state, &latest)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "secret_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	eventKey := ""
	action := "secret.revoke"
	target := name + "@all"
	if in.Version > 0 {
		var exists bool
		if err = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM secret_versions WHERE secret_id=$1 AND version=$2)`, secretID, in.Version).Scan(&exists); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		if !exists {
			writeError(w, 404, "secret_version_not_found")
			return
		}
		if _, err = tx.Exec(r.Context(), `UPDATE secret_versions SET revoked_at=coalesce(revoked_at,now()) WHERE secret_id=$1 AND version=$2`, secretID, in.Version); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		eventKey = fmt.Sprintf("secret.revoke:%s:v%d", secretID, in.Version)
		target = fmt.Sprintf("%s@v%d", name, in.Version)
	} else {
		if _, err = tx.Exec(r.Context(), `UPDATE secrets SET state='disabled',updated_at=now() WHERE id=$1`, secretID); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		if _, err = tx.Exec(r.Context(), `UPDATE secret_versions SET revoked_at=coalesce(revoked_at,now()) WHERE secret_id=$1`, secretID); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		state = "disabled"
		eventKey = fmt.Sprintf("secret.revoke:%s:all", secretID)
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	actor := adminFromContext(r).Username
	a.auditRequest(r, action, projectID+"/"+environment+"/"+name)
	var versionValue *int
	if in.Version > 0 {
		versionValue = &in.Version
	}
	a.secretAudit(r.Context(), eventKey, secretID, projectID, environment, name, versionValue, "", "", "", actor, action, target, "allowed")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": secretID, "projectId": projectID, "environment": environment, "name": name, "state": state, "latestVersion": latest, "revokedVersion": in.Version})
}

func (a *api) listSecretReferences(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	exists, err := a.projectExists(r.Context(), projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !exists {
		writeError(w, 404, "project_not_found")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT role_id,secret_refs FROM project_roles WHERE project_id=$1 ORDER BY role_id`, projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	type roleRefs struct {
		roleID string
		refs   []string
	}
	var roles []roleRefs
	for rows.Next() {
		var roleID string
		var raw []byte
		if rows.Scan(&roleID, &raw) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		var refs []string
		if json.Unmarshal(raw, &refs) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		roles = append(roles, roleRefs{roleID: roleID, refs: refs})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	items := []map[string]any{}
	for _, role := range roles {
		for _, name := range role.refs {
			item := map[string]any{"roleId": role.roleID, "name": name, "environment": projectsecret.DefaultEnvironment, "configured": false, "state": "missing", "latestVersion": 0}
			var id, state string
			var latest int
			err := a.db.QueryRow(r.Context(), `SELECT id,state,latest_version FROM secrets WHERE project_id=$1 AND environment=$2 AND name=$3`, projectID, projectsecret.DefaultEnvironment, name).Scan(&id, &state, &latest)
			if err == nil {
				item["configured"] = state == "active"
				item["state"] = state
				item["latestVersion"] = latest
				item["secretId"] = id
			} else if !errors.Is(err, pgx.ErrNoRows) {
				writeError(w, 500, "storage_error")
				return
			}
			items = append(items, item)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

func (a *api) listSecretGrants(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	exists, err := a.projectExists(r.Context(), projectID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !exists {
		writeError(w, 404, "project_not_found")
		return
	}
	name := r.URL.Query().Get("name")
	arguments := []any{projectID}
	query := `SELECT g.id,s.name,s.environment,v.version,g.job_id,g.attempt_id,g.purpose,g.expires_at,g.created_at,g.used_at,g.revoked_at FROM secret_grants g JOIN secrets s ON s.id=g.secret_id JOIN secret_versions v ON v.id=g.secret_version_id WHERE g.project_id=$1`
	if name != "" {
		query += ` AND s.name=$2`
		arguments = append(arguments, name)
	}
	query += ` ORDER BY g.created_at DESC,g.id DESC LIMIT 100`
	rows, err := a.db.Query(r.Context(), query, arguments...)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	now := time.Now().UTC()
	items := []map[string]any{}
	for rows.Next() {
		var id, name, environment, jobID, attemptID, purpose string
		var version int
		var expiresAt, createdAt time.Time
		var usedAt, revokedAt *time.Time
		if rows.Scan(&id, &name, &environment, &version, &jobID, &attemptID, &purpose, &expiresAt, &createdAt, &usedAt, &revokedAt) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		status := "active"
		if revokedAt != nil {
			status = "revoked"
		} else if usedAt != nil {
			status = "used"
		} else if !expiresAt.After(now) {
			status = "expired"
		}
		items = append(items, map[string]any{"grantId": id, "name": name, "environment": environment, "version": version, "jobId": jobID, "attemptId": attemptID, "purpose": purpose, "status": status, "expiresAt": expiresAt, "createdAt": createdAt, "usedAt": usedAt, "revokedAt": revokedAt})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

type testStepDefinition struct {
	Name       string   `json:"name"`
	Command    []string `json:"command"`
	SecretRefs []string `json:"secretRefs"`
}

type secretGrantInput struct {
	FencingToken int64  `json:"fencingToken"`
	Name         string `json:"name"`
	Environment  string `json:"environment"`
	Purpose      string `json:"purpose"`
	Step         string `json:"step"`
	TTLSeconds   int    `json:"ttlSeconds"`
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (a *api) createSecretGrant(w http.ResponseWriter, r *http.Request) {
	attemptID := r.PathValue("id")
	workerID := authenticatedWorkerID(r)
	var in secretGrantInput
	if readJSON(w, r, &in) != nil || in.FencingToken < 1 || projectsecret.ValidateName(in.Name) != nil || !projectsecret.ValidPurpose(in.Purpose) {
		writeError(w, 400, "invalid_secret_grant")
		return
	}
	environment, err := projectsecret.NormalizeEnvironment(in.Environment)
	if err != nil {
		writeError(w, 400, "invalid_secret_environment")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	var job, project string
	var fencing int64
	var definition, snapshot []byte
	err = tx.QueryRow(r.Context(), `SELECT l.job_id,l.fencing_token,t.project_id,a.role_snapshot,t.definition FROM attempts a JOIN leases l ON l.attempt_id=a.id JOIN jobs j ON j.id=a.job_id JOIN task_definitions t ON t.id=j.task_id AND t.revision=j.task_revision WHERE a.id=$1 AND a.worker_id=$2 AND a.state='running' AND l.expires_at>now() FOR UPDATE OF l`, attemptID, workerID).Scan(&job, &fencing, &project, &snapshot, &definition)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && fencing != in.FencingToken) {
		a.secretAudit(r.Context(), "", "", "", environment, in.Name, nil, "", attemptID, "", "worker:"+workerID, "grant.issue", in.Name+"@"+environment, "denied")
		writeError(w, 409, "stale_lease")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var roleData struct {
		SecretRefs []string `json:"secretRefs"`
	}
	_ = json.Unmarshal(snapshot, &roleData)
	var taskData struct {
		TestSteps []testStepDefinition `json:"testSteps"`
	}
	_ = json.Unmarshal(definition, &taskData)
	approved := false
	switch in.Purpose {
	case projectsecret.PurposeAgent:
		approved = containsString(roleData.SecretRefs, in.Name)
	case projectsecret.PurposeTestStep:
		for _, step := range taskData.TestSteps {
			if in.Step != "" && step.Name != in.Step {
				continue
			}
			if containsString(step.SecretRefs, in.Name) {
				approved = true
				break
			}
		}
	}
	if !approved {
		a.secretAudit(r.Context(), "", "", project, environment, in.Name, nil, job, attemptID, "", "worker:"+workerID, "grant.issue", in.Name+"@"+environment, "denied")
		writeError(w, 403, "secret_not_approved")
		return
	}
	var secretID string
	var versionID string
	var version int
	err = tx.QueryRow(r.Context(), `SELECT s.id,v.id,v.version FROM secrets s JOIN secret_versions v ON v.secret_id=s.id AND v.version=s.latest_version WHERE s.project_id=$1 AND s.environment=$2 AND s.name=$3 AND s.state='active' AND v.revoked_at IS NULL`, project, environment, in.Name).Scan(&secretID, &versionID, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		a.secretAudit(r.Context(), "", "", project, environment, in.Name, nil, job, attemptID, "", "worker:"+workerID, "grant.issue", in.Name+"@"+environment, "denied")
		writeError(w, 403, "secret_unavailable")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	grantID, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	grantToken, tokenHash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	expiresAt := time.Now().UTC().Add(projectsecret.GrantTTL(in.TTLSeconds))
	if _, err = tx.Exec(r.Context(), `INSERT INTO secret_grants(id,secret_id,secret_version_id,project_id,environment,job_id,attempt_id,purpose,token_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, grantID, secretID, versionID, project, environment, job, attemptID, in.Purpose, tokenHash, expiresAt); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.secretAudit(r.Context(), "grant.issue:"+grantID, secretID, project, environment, in.Name, &version, job, attemptID, grantID, "worker:"+workerID, "grant.issue", fmt.Sprintf("%s@v%d", in.Name, version), "allowed")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"grantId": grantID, "grantToken": grantToken, "name": in.Name, "environment": environment, "version": version, "purpose": in.Purpose, "jobId": job, "attemptId": attemptID, "expiresAt": expiresAt})
}

func (a *api) redeemSecretGrant(w http.ResponseWriter, r *http.Request) {
	grantID := r.PathValue("id")
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || len(auth) != len("Bearer ")+64 {
		writeError(w, 401, "unauthorized")
		return
	}
	rawToken := strings.TrimPrefix(auth, "Bearer ")
	tokenHash := sha256.Sum256([]byte(rawToken))
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	var projectID, secretID, name, environment, jobID, attemptID, purpose, backend, externalRef, attemptState string
	var version int
	var ciphertext []byte
	var expiresAt, createdAt time.Time
	var usedAt, revokedAt *time.Time
	err = tx.QueryRow(r.Context(), `SELECT g.project_id,g.secret_id,s.name,g.environment,g.job_id,g.attempt_id,g.purpose,v.version,v.backend,v.ciphertext,coalesce(v.external_ref,''),a.state,g.expires_at,g.created_at,g.used_at,g.revoked_at FROM secret_grants g JOIN secrets s ON s.id=g.secret_id JOIN secret_versions v ON v.id=g.secret_version_id JOIN attempts a ON a.id=g.attempt_id WHERE g.id=$1 AND g.token_hash=$2 FOR UPDATE OF g`, grantID, tokenHash[:]).Scan(&projectID, &secretID, &name, &environment, &jobID, &attemptID, &purpose, &version, &backend, &ciphertext, &externalRef, &attemptState, &expiresAt, &createdAt, &usedAt, &revokedAt)
	_ = createdAt
	_ = purpose
	if errors.Is(err, pgx.ErrNoRows) {
		a.secretAudit(r.Context(), "", "", "", "", "", nil, "", "", grantID, "secret-grant", "grant.use", grantID, "denied")
		writeError(w, 403, "invalid_grant")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if usedAt != nil {
		writeError(w, 409, "grant_already_used")
		return
	}
	if revokedAt != nil {
		writeError(w, 403, "grant_revoked")
		return
	}
	if !expiresAt.After(time.Now().UTC()) {
		a.secretAudit(r.Context(), "grant.denied:"+grantID+":expired", secretID, projectID, environment, name, &version, jobID, attemptID, grantID, "secret-grant", "grant.use", fmt.Sprintf("%s@v%d", name, version), "denied")
		writeError(w, 403, "grant_expired")
		return
	}
	if attemptState != "running" {
		writeError(w, 403, "attempt_not_running")
		return
	}
	var leaseActive bool
	if err = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM leases WHERE attempt_id=$1 AND expires_at>now())`, attemptID).Scan(&leaseActive); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !leaseActive {
		writeError(w, 403, "attempt_not_running")
		return
	}
	var value string
	if backend == projectsecret.BackendLocal {
		value, err = a.openSecretValue(secretID, version, ciphertext)
		if err != nil {
			_ = tx.Rollback(r.Context())
			a.secretAudit(r.Context(), "", secretID, projectID, environment, name, &version, jobID, attemptID, grantID, "secret-grant", "grant.use", fmt.Sprintf("%s@v%d", name, version), "denied")
			writeError(w, 503, "secret_unavailable")
			return
		}
	} else if backend == projectsecret.BackendVault {
		value, err = a.vaultClient().ReadPath(r.Context(), externalRef, version)
		if err != nil {
			_ = tx.Rollback(r.Context())
			a.secretAudit(r.Context(), "grant.denied:"+grantID+":backend", secretID, projectID, environment, name, &version, jobID, attemptID, grantID, "secret-grant", "grant.use", fmt.Sprintf("%s@v%d", name, version), "denied")
			secretBackendError(w, err)
			return
		}
	} else {
		_ = tx.Rollback(r.Context())
		writeError(w, 503, "secret_backend_unavailable")
		return
	}
	command, err := tx.Exec(r.Context(), `UPDATE secret_grants SET used_at=now() WHERE id=$1 AND used_at IS NULL`, grantID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if command.RowsAffected() != 1 {
		writeError(w, 409, "grant_already_used")
		return
	}
	if _, err = tx.Exec(r.Context(), `UPDATE secret_versions SET last_used_at=now() WHERE id=(SELECT secret_version_id FROM secret_grants WHERE id=$1)`, grantID); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.secretAudit(r.Context(), "grant.use:"+grantID, secretID, projectID, environment, name, &version, jobID, attemptID, grantID, "secret-grant", "grant.use", fmt.Sprintf("%s@v%d", name, version), "allowed")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"grantId": grantID, "name": name, "environment": environment, "version": version, "value": value, "expiresAt": expiresAt})
}
