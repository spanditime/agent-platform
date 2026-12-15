package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
)

type apiProviderInput struct {
	ID      string `json:"id"`
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
	Enabled bool   `json:"enabled"`
}

func validProviderURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.HasSuffix(raw, "/") {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	return u.Scheme == "http" && u.Hostname() == "127.0.0.1"
}

func (a *api) providerExists(r *http.Request, id string) bool {
	if id == "chatgpt" {
		return true
	}
	if !identifier.MatchString(id) {
		return false
	}
	var found string
	return a.db.QueryRow(r.Context(), `SELECT id FROM api_providers WHERE id=$1`, id).Scan(&found) == nil
}

func (a *api) sealAPIKey(providerID, secret string) ([]byte, error) {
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
	return gcm.Seal(nonce, nonce, []byte(secret), []byte("agent-platform-api-provider-v1:"+providerID)), nil
}

func (a *api) openAPIKey(providerID string, sealed []byte) (string, error) {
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
		return "", errors.New("invalid provider key")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte("agent-platform-api-provider-v1:"+providerID))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func (a *api) createAPIProvider(w http.ResponseWriter, r *http.Request) {
	var in apiProviderInput
	if readJSON(w, r, &in) != nil || !identifier.MatchString(in.ID) || in.ID == "chatgpt" || !validProviderURL(in.BaseURL) || len(in.APIKey) < 8 || len(in.APIKey) > 4096 {
		writeError(w, 400, "invalid_provider")
		return
	}
	if a.credentialCollision(in.APIKey) {
		writeError(w, 400, "credential_purpose_collision")
		return
	}
	sealed, err := a.sealAPIKey(in.ID, in.APIKey)
	if err != nil {
		writeError(w, 503, "credential_key_unavailable")
		return
	}
	_, err = a.db.Exec(r.Context(), `INSERT INTO api_providers(id,base_url,key_ciphertext,enabled) VALUES($1,$2,$3,$4)`, in.ID, in.BaseURL, sealed, in.Enabled)
	if conflict(err) {
		writeError(w, 409, "provider_exists")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	a.auditRequest(r, "provider.create", in.ID)
	writeJSON(w, 201, map[string]any{"id": in.ID, "baseUrl": in.BaseURL, "enabled": in.Enabled, "revision": 1})
}

func (a *api) updateAPIProvider(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
		Enabled bool   `json:"enabled"`
	}
	if !identifier.MatchString(id) || id == "chatgpt" || readJSON(w, r, &in) != nil || !validProviderURL(in.BaseURL) || len(in.APIKey) > 4096 {
		writeError(w, 400, "invalid_provider")
		return
	}
	var sealed []byte
	if in.APIKey != "" {
		if len(in.APIKey) < 8 {
			writeError(w, 400, "invalid_provider")
			return
		}
		if a.credentialCollision(in.APIKey) {
			writeError(w, 400, "credential_purpose_collision")
			return
		}
		var err error
		sealed, err = a.sealAPIKey(id, in.APIKey)
		if err != nil {
			writeError(w, 503, "credential_key_unavailable")
			return
		}
	}
	var revision int64
	err := a.db.QueryRow(r.Context(), `UPDATE api_providers SET base_url=$2,key_ciphertext=coalesce($3,key_ciphertext),enabled=$4,revision=revision+1,updated_at=now() WHERE id=$1 RETURNING revision`, id, in.BaseURL, sealed, in.Enabled).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "provider_not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	a.auditRequest(r, "provider.update", id)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"id": id, "baseUrl": in.BaseURL, "enabled": in.Enabled, "revision": revision})
}

func (a *api) listAPIProviders(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT id,base_url,enabled,revision FROM api_providers ORDER BY id`)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, base string
		var enabled bool
		var rev int64
		if rows.Scan(&id, &base, &enabled, &rev) != nil {
			writeError(w, 500, "storage_error")
			return
		}
		items = append(items, map[string]any{"id": id, "baseUrl": base, "enabled": enabled, "revision": rev})
	}
	if rows.Err() != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, items)
}

func (a *api) apiProviderCredential(ctx context.Context, id string, expectedRevision int64) (string, string, error) {
	var base string
	var sealed []byte
	var revision int64
	err := a.db.QueryRow(ctx, `SELECT base_url,key_ciphertext,revision FROM api_providers WHERE id=$1 AND enabled=true`, id).Scan(&base, &sealed, &revision)
	if err != nil || (expectedRevision > 0 && revision != expectedRevision) {
		return "", "", errors.New("provider unavailable")
	}
	secret, err := a.openAPIKey(id, sealed)
	if err != nil {
		return "", "", err
	}
	return base + "/responses", secret, nil
}

func (a *api) apiProviderRevision(ctx context.Context, id string) (int64, error) {
	var revision int64
	var sealed []byte
	err := a.db.QueryRow(ctx, `SELECT revision,key_ciphertext FROM api_providers WHERE id=$1 AND enabled=true`, id).Scan(&revision, &sealed)
	if err != nil {
		return 0, err
	}
	_, err = a.openAPIKey(id, sealed)
	return revision, err
}
