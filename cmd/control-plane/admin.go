package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
	"golang.org/x/crypto/argon2"
)

const (
	adminSessionCookie = "ap_admin_session"
	adminSessionTTL    = 12 * time.Hour
	adminReauthWindow  = 15 * time.Minute
)

var adminUsername = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

type adminPrincipal struct {
	Username           string
	UserID             string
	SessionID          string
	SessionHash        []byte
	CSRFToken          string
	Legacy             bool
	MustChangePassword bool
	LastReauthAt       time.Time
}

type adminContextKey struct{}

func adminFromContext(r *http.Request) adminPrincipal {
	p, _ := r.Context().Value(adminContextKey{}).(adminPrincipal)
	return p
}

// Argon2id parameters are recorded with each hash so future changes remain compatible.
func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	const memory, iterations, threads = 64 * 1024, 3, 2
	hash := argon2.IDKey([]byte(password), salt, iterations, memory, threads, 32)
	return fmt.Sprintf("argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", memory, iterations, threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(hash)), nil
}

func verifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "argon2id" || parts[1] != "v=19" {
		return false
	}
	var memory, iterations uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil || memory == 0 || iterations == 0 || threads == 0 || memory > 1024*1024 || iterations > 20 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(salt) < 8 {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(expected) < 16 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, iterations, memory, threads, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func validAdminPassword(password string) bool {
	return len(password) >= 8 && len(password) <= 1024
}

func sessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func sessionHash(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// The CSRF token is derived from the HTTP-only session cookie so the server
// stores only a hash and can return the same token after a page reload.
func csrfTokenForSession(rawSession string) string {
	sum := sha256.Sum256([]byte("agent-platform-csrf-v1:" + rawSession))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func hashBytes(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}

func credentialCollision(cfg config.ControlPlane, value string) bool {
	return credentialCollisionExcept(cfg, value, false)
}

func credentialCollisionExcept(cfg config.ControlPlane, value string, excludeAdminPassword bool) bool {
	if value == "" {
		return false
	}
	candidates := []string{cfg.AdminToken, cfg.IntegrationToken, cfg.BootstrapSecret, cfg.ForgejoAuthorization, cfg.ForgejoWebhookSecret, cfg.ChatGPTCredentialKey, cfg.VaultToken}
	if !excludeAdminPassword {
		candidates = append(candidates, cfg.AdminPassword)
	}
	for _, candidate := range candidates {
		if candidate != "" && subtle.ConstantTimeCompare([]byte(value), []byte(candidate)) == 1 {
			return true
		}
	}
	return false
}

func (a *api) credentialCollision(value string) bool {
	return credentialCollision(a.cfg, value)
}

func (a *api) secureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (a *api) setSessionCookie(w http.ResponseWriter, r *http.Request, raw string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookie,
		Value:    raw,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   a.secureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *api) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookie,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.secureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *api) issueSession(ctx context.Context, userID string) (string, string, time.Time, error) {
	raw, err := sessionToken()
	if err != nil {
		return "", "", time.Time{}, err
	}
	id, err := randomID()
	if err != nil {
		return "", "", time.Time{}, err
	}
	csrf := csrfTokenForSession(raw)
	expires := time.Now().UTC().Add(adminSessionTTL)
	_, err = a.db.Exec(ctx, `INSERT INTO admin_sessions(id,user_id,session_hash,csrf_secret_hash,expires_at,last_reauth_at) VALUES($1,$2,$3,$4,$5,now())`, id, userID, sessionHash(raw), hashBytes(csrf), expires)
	if err != nil {
		return "", "", time.Time{}, err
	}
	return raw, csrf, expires, nil
}

func (a *api) audit(ctx context.Context, actor, action, target string) {
	if a.db == nil {
		return
	}
	_, _ = a.db.Exec(ctx, `INSERT INTO admin_audit(actor,action,target) VALUES($1,$2,$3)`, actor, action, target)
}

func (a *api) auditRequest(r *http.Request, action, target string) {
	actor := adminFromContext(r).Username
	if actor == "" {
		actor = "system"
	}
	a.audit(r.Context(), actor, action, target)
}

func (a *api) countAdministrators(ctx context.Context) (int, error) {
	if a.db == nil {
		return 0, errors.New("database unavailable")
	}
	var count int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM admin_users`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (a *api) bootstrapStatus(w http.ResponseWriter, r *http.Request) {
	count, err := a.countAdministrators(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	loopback := a.loopbackSettingsAvailable()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{
		"setupRequired":           count == 0,
		"loopback":                loopback,
		"bootstrapSecretRequired": !loopback,
	})
}

func (a *api) completeBootstrap(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username        string `json:"username"`
		Password        string `json:"password"`
		BootstrapSecret string `json:"bootstrapSecret"`
	}
	if readJSON(w, r, &in) != nil || !adminUsername.MatchString(in.Username) || !validAdminPassword(in.Password) {
		writeError(w, 400, "invalid_administrator")
		return
	}
	if a.credentialCollision(in.Password) {
		writeError(w, 400, "credential_purpose_collision")
		return
	}
	if !a.loopbackSettingsAvailable() {
		if a.cfg.BootstrapSecret == "" || subtle.ConstantTimeCompare([]byte(in.BootstrapSecret), []byte(a.cfg.BootstrapSecret)) != 1 {
			writeError(w, 403, "invalid_bootstrap_secret")
			return
		}
	}
	encoded, err := hashPassword(in.Password)
	if err != nil {
		writeError(w, 500, "password_hash_failed")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtext('agent-platform-bootstrap'))`); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var existing int
	if err = tx.QueryRow(r.Context(), `SELECT count(*) FROM admin_users`).Scan(&existing); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if existing > 0 {
		writeError(w, 409, "administrator_exists")
		return
	}
	userID, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO admin_users(id,username,password_hash,password_changed_at) VALUES($1,$2,$3,now())`, userID, in.Username, encoded)
	if err != nil {
		if conflict(err) {
			writeError(w, 409, "administrator_exists")
			return
		}
		writeError(w, 500, "storage_error")
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO bootstrap_state(id,administrator_created,provisioning_method) VALUES(1,true,'interactive') ON CONFLICT(id) DO UPDATE SET administrator_created=true,provisioning_method='interactive',updated_at=now()`)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO admin_audit(actor,action,target) VALUES($1,'bootstrap.create',$1)`, in.Username)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	raw, csrf, expires, err := a.issueSessionInTx(r.Context(), tx, userID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.setSessionCookie(w, r, raw, expires)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"username": in.Username, "csrfToken": csrf, "mustChangePassword": false})
}

func (a *api) issueSessionInTx(ctx context.Context, tx pgx.Tx, userID string) (string, string, time.Time, error) {
	raw, err := sessionToken()
	if err != nil {
		return "", "", time.Time{}, err
	}
	id, err := randomID()
	if err != nil {
		return "", "", time.Time{}, err
	}
	csrf := csrfTokenForSession(raw)
	expires := time.Now().UTC().Add(adminSessionTTL)
	_, err = tx.Exec(ctx, `INSERT INTO admin_sessions(id,user_id,session_hash,csrf_secret_hash,expires_at,last_reauth_at) VALUES($1,$2,$3,$4,$5,now())`, id, userID, sessionHash(raw), hashBytes(csrf), expires)
	if err != nil {
		return "", "", time.Time{}, err
	}
	return raw, csrf, expires, nil
}

func (a *api) signIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if readJSON(w, r, &in) != nil || !adminUsername.MatchString(in.Username) || in.Password == "" || len(in.Password) > 1024 {
		writeError(w, 400, "invalid_credentials")
		return
	}
	var id, encoded string
	var disabled, mustChange bool
	err := a.db.QueryRow(r.Context(), `SELECT id,password_hash,disabled,must_change_password FROM admin_users WHERE username=$1`, in.Username).Scan(&id, &encoded, &disabled, &mustChange)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && disabled) || (err == nil && !verifyPassword(encoded, in.Password)) {
		writeError(w, 401, "invalid_credentials")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if _, err = a.db.Exec(r.Context(), `UPDATE admin_users SET last_login_at=now() WHERE id=$1`, id); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	raw, csrf, expires, err := a.issueSession(r.Context(), id)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.audit(r.Context(), in.Username, "admin.sign_in", in.Username)
	a.setSessionCookie(w, r, raw, expires)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"username": in.Username, "csrfToken": csrf, "mustChangePassword": mustChange})
}

func (a *api) sessionStatus(w http.ResponseWriter, r *http.Request) {
	p := adminFromContext(r)
	response := map[string]any{
		"authenticated":      true,
		"username":           p.Username,
		"authMode":           "session",
		"mustChangePassword": p.MustChangePassword,
	}
	if p.Legacy {
		response["authMode"] = "legacy"
	} else {
		response["csrfToken"] = p.CSRFToken
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, response)
}

func (a *api) signOut(w http.ResponseWriter, r *http.Request) {
	p := adminFromContext(r)
	if p.Legacy {
		writeError(w, 403, "session_required")
		return
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE admin_sessions SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL`, p.SessionID); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.audit(r.Context(), p.Username, "admin.sign_out", p.Username)
	a.clearSessionCookie(w, r)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]bool{"signedOut": true})
}

func (a *api) reauthenticate(w http.ResponseWriter, r *http.Request) {
	p := adminFromContext(r)
	if p.Legacy {
		writeError(w, 403, "session_required")
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if readJSON(w, r, &in) != nil || in.Password == "" || len(in.Password) > 1024 {
		writeError(w, 400, "invalid_credentials")
		return
	}
	var encoded string
	if err := a.db.QueryRow(r.Context(), `SELECT password_hash FROM admin_users WHERE id=$1 AND disabled=false`, p.UserID).Scan(&encoded); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !verifyPassword(encoded, in.Password) {
		writeError(w, 401, "invalid_credentials")
		return
	}
	if _, err := a.db.Exec(r.Context(), `UPDATE admin_sessions SET last_reauth_at=now() WHERE id=$1`, p.SessionID); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.audit(r.Context(), p.Username, "admin.reauth", p.Username)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]bool{"reauthenticated": true})
}

func (a *api) changePassword(w http.ResponseWriter, r *http.Request) {
	p := adminFromContext(r)
	if p.Legacy {
		writeError(w, 403, "session_required")
		return
	}
	var in struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if readJSON(w, r, &in) != nil || in.CurrentPassword == "" || !validAdminPassword(in.NewPassword) {
		writeError(w, 400, "invalid_password_change")
		return
	}
	if a.credentialCollision(in.NewPassword) {
		writeError(w, 400, "credential_purpose_collision")
		return
	}
	var encoded string
	if err := a.db.QueryRow(r.Context(), `SELECT password_hash FROM admin_users WHERE id=$1`, p.UserID).Scan(&encoded); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !verifyPassword(encoded, in.CurrentPassword) {
		writeError(w, 401, "invalid_credentials")
		return
	}
	next, err := hashPassword(in.NewPassword)
	if err != nil {
		writeError(w, 500, "password_hash_failed")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `UPDATE admin_users SET password_hash=$2,must_change_password=false,password_changed_at=now() WHERE id=$1`, p.UserID, next)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	_, err = tx.Exec(r.Context(), `UPDATE admin_sessions SET revoked_at=now() WHERE user_id=$1 AND id<>$2 AND revoked_at IS NULL`, p.UserID, p.SessionID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO admin_audit(actor,action,target) VALUES($1,'admin.password_change',$1)`, p.Username)
	if err != nil || tx.Commit(r.Context()) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]bool{"changed": true})
}

// provisionDefaultAdministrator implements container-style first-boot provisioning.
// It never overwrites an existing administrator and writes a generated password
// to the supplied operator-only writer exactly once.
func provisionDefaultAdministrator(ctx context.Context, db *pgxpool.Pool, cfg config.ControlPlane, output io.Writer) (bool, error) {
	if cfg.AdminUser == "" {
		return false, nil
	}
	if !adminUsername.MatchString(cfg.AdminUser) {
		return false, errors.New("AP_ADMIN_USER: invalid administrator username")
	}
	var existing int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM admin_users`).Scan(&existing); err != nil {
		return false, err
	}
	if existing > 0 {
		return false, nil
	}
	password := cfg.AdminPassword
	generated := false
	if password == "" {
		b := make([]byte, 24)
		if _, err := rand.Read(b); err != nil {
			return false, err
		}
		password = base64.RawURLEncoding.EncodeToString(b)
		generated = true
	}
	if !validAdminPassword(password) {
		return false, errors.New("AP_ADMIN_PASSWORD: password must contain at least 8 characters")
	}
	if credentialCollisionExcept(cfg, password, true) {
		return false, errors.New("administrator password must be distinct from other credentials")
	}
	encoded, err := hashPassword(password)
	if err != nil {
		return false, err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('agent-platform-bootstrap'))`); err != nil {
		return false, err
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM admin_users`).Scan(&count); err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}
	id, err := randomID()
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO admin_users(id,username,password_hash,must_change_password,password_changed_at) VALUES($1,$2,$3,$4,now())`, id, cfg.AdminUser, encoded, generated)
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO bootstrap_state(id,administrator_created,provisioning_method) VALUES(1,true,'environment') ON CONFLICT(id) DO UPDATE SET administrator_created=true,provisioning_method='environment',updated_at=now()`)
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO admin_audit(actor,action,target) VALUES('bootstrap','bootstrap.environment',$1)`, cfg.AdminUser)
	if err != nil {
		return false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return false, err
	}
	if generated && output != nil {
		_, _ = fmt.Fprintf(output, "Generated administrator password for %s (shown once): %s\n", cfg.AdminUser, password)
	}
	return true, nil
}

func recoverAdministrator(ctx context.Context, db *pgxpool.Pool, username, password string) error {
	if !adminUsername.MatchString(username) {
		return errors.New("invalid administrator username")
	}
	if !validAdminPassword(password) {
		return errors.New("password must contain at least 8 characters")
	}
	encoded, err := hashPassword(password)
	if err != nil {
		return err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `SELECT id FROM admin_users WHERE username=$1 FOR UPDATE`, username).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("administrator not found; use first-boot setup")
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE admin_users SET password_hash=$2,disabled=false,must_change_password=false,password_changed_at=now() WHERE id=$1`, id, encoded); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO admin_audit(actor,action,target) VALUES('local-recovery','admin.recover',$1)`, username); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
