package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/spanditime/agent-platform/internal/domain/projectbot"
)

var botForgejoUser = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

type botPrincipal struct {
	KeyID       string
	BotID       string
	ProjectID   string
	ForgejoUser string
	Scopes      []string
}

type botContextKey struct{}

func botFromContext(r *http.Request) botPrincipal {
	p, _ := r.Context().Value(botContextKey{}).(botPrincipal)
	return p
}

func newBotKey() (string, []byte, error) {
	return workerToken()
}

func (a *api) sealBotForgejoToken(botID, token string) ([]byte, error) {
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
	return gcm.Seal(nonce, nonce, []byte(token), []byte("agent-platform-bot-forgejo-v1:"+botID)), nil
}

func (a *api) openBotForgejoToken(botID string, sealed []byte) (string, error) {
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
		return "", errors.New("invalid bot credential")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte("agent-platform-bot-forgejo-v1:"+botID))
	if err != nil {
		return "", errors.New("invalid bot credential")
	}
	return string(plain), nil
}

func (a *api) botForgejoAuthorization(ctx context.Context, botID, forgejoUser string) (string, error) {
	var sealed []byte
	if err := a.db.QueryRow(ctx, `SELECT token_ciphertext FROM bot_forgejo_credentials WHERE bot_id=$1`, botID).Scan(&sealed); err != nil {
		return "", err
	}
	token, err := a.openBotForgejoToken(botID, sealed)
	if err != nil {
		return "", err
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(forgejoUser+":"+token)), nil
}

func (a *api) botAudit(ctx context.Context, botID, projectID, action, target, revision, outcome string) {
	if a.db == nil {
		return
	}
	if len(target) > 512 {
		target = target[:512]
	}
	var bot, project any
	if botID != "" {
		bot = botID
	}
	if projectID != "" {
		project = projectID
	}
	_, _ = a.db.Exec(ctx, `INSERT INTO bot_audit(bot_id,project_id,action,target,revision,outcome) VALUES($1,$2,$3,$4,$5,$6)`, bot, project, action, target, nilIfEmpty(revision), outcome)
}

func nilIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func (a *api) createBot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID            string     `json:"id"`
		ProjectID     string     `json:"projectId"`
		ForgejoUser   string     `json:"forgejoUser"`
		ForgejoToken  string     `json:"forgejoToken"`
		Scopes        []string   `json:"scopes"`
		BranchPattern string     `json:"branchPattern"`
		ExpiresAt     *time.Time `json:"expiresAt"`
	}
	if readJSON(w, r, &in) != nil || !identifier.MatchString(in.ProjectID) || !botForgejoUser.MatchString(in.ForgejoUser) || len(in.ForgejoToken) < 8 || len(in.ForgejoToken) > 4096 {
		writeError(w, 400, "invalid_bot")
		return
	}
	scopes, err := projectbot.ParseScopes(in.Scopes)
	if err != nil {
		writeError(w, 400, "invalid_bot_scopes")
		return
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now().UTC()) {
		writeError(w, 400, "invalid_bot")
		return
	}
	if in.ID == "" {
		id, err := randomID()
		if err != nil {
			writeError(w, 500, "id_error")
			return
		}
		in.ID = "bot-" + id[:16]
	} else if !identifier.MatchString(in.ID) {
		writeError(w, 400, "invalid_bot")
		return
	}
	if in.BranchPattern == "" {
		in.BranchPattern = "bot/" + in.ID + "/*"
	}
	if projectbot.ValidateBranchPattern(in.BranchPattern) != nil {
		writeError(w, 400, "invalid_bot")
		return
	}
	var stableBranch string
	err = a.db.QueryRow(r.Context(), `SELECT stable_branch FROM projects WHERE id=$1`, in.ProjectID).Scan(&stableBranch)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 400, "project_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if projectbot.BranchAllowed(in.BranchPattern, stableBranch) {
		writeError(w, 400, "invalid_bot")
		return
	}
	if a.credentialCollision(in.ForgejoToken) {
		writeError(w, 400, "credential_purpose_collision")
		return
	}
	sealed, err := a.sealBotForgejoToken(in.ID, in.ForgejoToken)
	if err != nil {
		writeError(w, 503, "credential_key_unavailable")
		return
	}
	apiKey, keyHash, err := newBotKey()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	keyID, err := randomID()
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
	_, err = tx.Exec(r.Context(), `INSERT INTO project_bots(id,project_id,forgejo_user,state,branch_pattern) VALUES($1,$2,$3,'active',$4)`, in.ID, in.ProjectID, in.ForgejoUser, in.BranchPattern)
	if conflict(err) {
		writeError(w, 409, "bot_exists")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err = tx.Exec(r.Context(), `INSERT INTO bot_forgejo_credentials(bot_id,token_ciphertext) VALUES($1,$2)`, in.ID, sealed); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var createdAt time.Time
	err = tx.QueryRow(r.Context(), `INSERT INTO bot_api_keys(id,bot_id,key_hash,scopes,expires_at) VALUES($1,$2,$3,$4,$5) RETURNING created_at`, keyID, in.ID, keyHash, scopes, in.ExpiresAt).Scan(&createdAt)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditRequest(r, "bot.create", in.ID)
	a.botAudit(r.Context(), in.ID, in.ProjectID, "bot.create", in.ID, keyID, "allowed")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"id": in.ID, "projectId": in.ProjectID, "forgejoUser": in.ForgejoUser, "state": "active", "scopes": scopes, "branchPattern": in.BranchPattern, "apiKey": apiKey, "keyId": keyID, "createdAt": createdAt, "expiresAt": in.ExpiresAt})
}

func (a *api) listBots(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT b.id,b.project_id,b.forgejo_user,b.state,b.branch_pattern,b.created_at,b.last_used_at,coalesce(k.scopes,ARRAY[]::text[]),k.expires_at,k.revoked_at FROM project_bots b LEFT JOIN LATERAL (SELECT scopes,expires_at,revoked_at FROM bot_api_keys WHERE bot_id=b.id ORDER BY created_at DESC,id DESC LIMIT 1) k ON true ORDER BY b.id`)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, project, user, state, pattern string
		var scopes []string
		var createdAt time.Time
		var lastUsed, expiresAt, revokedAt *time.Time
		if rows.Scan(&id, &project, &user, &state, &pattern, &createdAt, &lastUsed, &scopes, &expiresAt, &revokedAt) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, botMetadata(id, project, user, state, pattern, scopes, createdAt, lastUsed, expiresAt, revokedAt))
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

func botMetadata(id, project, user, state, pattern string, scopes []string, createdAt time.Time, lastUsed, expiresAt, revokedAt *time.Time) map[string]any {
	return map[string]any{"id": id, "projectId": project, "forgejoUser": user, "state": state, "branchPattern": pattern, "scopes": scopes, "createdAt": createdAt, "lastUsedAt": lastUsed, "expiresAt": expiresAt, "keyRevokedAt": revokedAt}
}

func (a *api) getBot(w http.ResponseWriter, r *http.Request) {
	var id, project, user, state, pattern string
	var scopes []string
	var createdAt time.Time
	var lastUsed, expiresAt, revokedAt *time.Time
	err := a.db.QueryRow(r.Context(), `SELECT b.id,b.project_id,b.forgejo_user,b.state,b.branch_pattern,b.created_at,b.last_used_at,coalesce(k.scopes,ARRAY[]::text[]),k.expires_at,k.revoked_at FROM project_bots b LEFT JOIN LATERAL (SELECT scopes,expires_at,revoked_at FROM bot_api_keys WHERE bot_id=b.id ORDER BY created_at DESC,id DESC LIMIT 1) k ON true WHERE b.id=$1`, r.PathValue("id")).Scan(&id, &project, &user, &state, &pattern, &createdAt, &lastUsed, &scopes, &expiresAt, &revokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "bot_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, botMetadata(id, project, user, state, pattern, scopes, createdAt, lastUsed, expiresAt, revokedAt))
}

func (a *api) rotateBot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var state string
	err := a.db.QueryRow(r.Context(), `SELECT state FROM project_bots WHERE id=$1`, id).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "bot_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if state != "active" {
		writeError(w, 409, "bot_revoked")
		return
	}
	var oldKeyID string
	var scopes []string
	var oldExpires *time.Time
	err = a.db.QueryRow(r.Context(), `SELECT id,scopes,expires_at FROM bot_api_keys WHERE bot_id=$1 AND revoked_at IS NULL ORDER BY created_at DESC,id DESC LIMIT 1`, id).Scan(&oldKeyID, &scopes, &oldExpires)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 409, "bot_key_unavailable")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	apiKey, keyHash, err := newBotKey()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	keyID, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	var expiresAt *time.Time
	if oldExpires != nil && oldExpires.After(time.Now().UTC()) {
		expiresAt = oldExpires
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `UPDATE bot_api_keys SET revoked_at=now() WHERE bot_id=$1 AND revoked_at IS NULL`, id); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var createdAt time.Time
	err = tx.QueryRow(r.Context(), `INSERT INTO bot_api_keys(id,bot_id,key_hash,scopes,expires_at,rotated_from) VALUES($1,$2,$3,$4,$5,$6) RETURNING created_at`, keyID, id, keyHash, scopes, expiresAt, oldKeyID).Scan(&createdAt)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var project string
	_ = a.db.QueryRow(r.Context(), `SELECT project_id FROM project_bots WHERE id=$1`, id).Scan(&project)
	a.auditRequest(r, "bot.rotate", id)
	a.botAudit(r.Context(), id, project, "key.rotate", keyID, keyID, "allowed")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": id, "projectId": project, "keyId": keyID, "apiKey": apiKey, "scopes": scopes, "createdAt": createdAt, "expiresAt": expiresAt})
}

func (a *api) revokeBot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	var project string
	err = tx.QueryRow(r.Context(), `UPDATE project_bots SET state='revoked' WHERE id=$1 RETURNING project_id`, id).Scan(&project)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "bot_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err = tx.Exec(r.Context(), `UPDATE bot_api_keys SET revoked_at=now() WHERE bot_id=$1 AND revoked_at IS NULL`, id); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditRequest(r, "bot.revoke", id)
	a.botAudit(r.Context(), id, project, "bot.revoke", id, "", "allowed")
	writeJSON(w, 200, map[string]string{"id": id, "state": "revoked"})
}

func (a *api) listBotAudit(w http.ResponseWriter, r *http.Request) {
	var exists bool
	if err := a.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM project_bots WHERE id=$1)`, r.PathValue("id")).Scan(&exists); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !exists {
		writeError(w, 404, "bot_not_found")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id,coalesce(bot_id,''),coalesce(project_id,''),action,target,coalesce(revision,''),outcome,created_at FROM bot_audit WHERE bot_id=$1 ORDER BY created_at DESC,id DESC LIMIT 100`, r.PathValue("id"))
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var rowID int64
		var botID, project, action, target, revision, outcome string
		var createdAt time.Time
		if rows.Scan(&rowID, &botID, &project, &action, &target, &revision, &outcome, &createdAt) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"id": rowID, "botId": botID, "projectId": project, "action": action, "target": target, "revision": revision, "outcome": outcome, "createdAt": createdAt})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

func (a *api) botAuth(requiredScope string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pathProject := r.PathValue("id")
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") || len(auth) != len("Bearer ")+64 {
			a.botAudit(r.Context(), "", pathProject, "auth.denied", r.Method+" "+r.URL.Path, "", "denied")
			writeError(w, 401, "unauthorized")
			return
		}
		raw := strings.TrimPrefix(auth, "Bearer ")
		hash := sha256.Sum256([]byte(raw))
		var p botPrincipal
		var state string
		var expiresAt, revokedAt *time.Time
		err := a.db.QueryRow(r.Context(), `SELECT k.id,k.bot_id,b.project_id,b.forgejo_user,b.state,k.scopes,k.expires_at,k.revoked_at FROM bot_api_keys k JOIN project_bots b ON b.id=k.bot_id WHERE k.key_hash=$1`, hash[:]).Scan(&p.KeyID, &p.BotID, &p.ProjectID, &p.ForgejoUser, &state, &p.Scopes, &expiresAt, &revokedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			a.botAudit(r.Context(), "", pathProject, "auth.denied", r.Method+" "+r.URL.Path, "", "denied")
			writeError(w, 401, "unauthorized")
			return
		}
		if err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		if revokedAt != nil || state != "active" || (expiresAt != nil && !expiresAt.After(time.Now().UTC())) {
			a.botAudit(r.Context(), p.BotID, p.ProjectID, "auth.denied", r.Method+" "+r.URL.Path, p.KeyID, "denied")
			writeError(w, 401, "unauthorized")
			return
		}
		if pathProject != "" && subtle.ConstantTimeCompare([]byte(pathProject), []byte(p.ProjectID)) != 1 {
			a.botAudit(r.Context(), p.BotID, p.ProjectID, "project.mismatch", pathProject, "", "denied")
			writeError(w, 403, "wrong_project")
			return
		}
		if !projectbot.HasScope(p.Scopes, requiredScope) {
			a.botAudit(r.Context(), p.BotID, p.ProjectID, "scope.denied", requiredScope+":"+r.URL.Path, "", "denied")
			writeError(w, 403, "insufficient_scope")
			return
		}
		if _, err = a.db.Exec(r.Context(), `UPDATE project_bots SET last_used_at=now() WHERE id=$1`, p.BotID); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "auth", r.Method+" "+r.URL.Path, p.KeyID, "allowed")
		next(w, r.WithContext(context.WithValue(r.Context(), botContextKey{}, p)))
	}
}
