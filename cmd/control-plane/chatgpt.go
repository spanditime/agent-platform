package main

import (
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const chatGPTResource = "https://api.openai.com/v1"
const chatGPTScope = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"

type oauthPending struct {
	verifier, nonce, clientID, hostID, redirect string
	created                                     time.Time
}

type chatGPTTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	Scope        string `json:"scope"`
	ExpiresIn    int64  `json:"expires_in"`
}

func randomURLToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (a *api) oauthURL(kind string) string {
	switch kind {
	case "authorize":
		if a.cfg.ChatGPTAuthorizeURL != "" {
			return a.cfg.ChatGPTAuthorizeURL
		}
		return "https://auth.openai.com/api/accounts/authorize"
	case "token":
		if a.cfg.ChatGPTTokenURL != "" {
			return a.cfg.ChatGPTTokenURL
		}
		return "https://auth.openai.com/api/accounts/oauth/token"
	case "jwks":
		if a.cfg.ChatGPTJWKSURL != "" {
			return a.cfg.ChatGPTJWKSURL
		}
		return "https://auth.openai.com/.well-known/jwks.json"
	case "discovery":
		if a.cfg.ChatGPTDiscoveryURL != "" {
			return a.cfg.ChatGPTDiscoveryURL
		}
		return "https://auth.openai.com/.well-known/openid-configuration"
	}
	return ""
}

func (a *api) credentialKey() ([]byte, error) {
	encoded := a.cfg.ChatGPTCredentialKey
	if encoded == "" && a.cfg.ChatGPTKeyFile != "" {
		info, err := os.Lstat(a.cfg.ChatGPTKeyFile)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return nil, errors.New("ChatGPT credential key unavailable")
		}
		data, err := os.ReadFile(a.cfg.ChatGPTKeyFile)
		if err != nil {
			return nil, errors.New("ChatGPT credential key unavailable")
		}
		encoded = strings.TrimSpace(string(data))
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, errors.New("ChatGPT credential key unavailable")
	}
	return key, nil
}

func (a *api) sealTokens(tokens chatGPTTokens) ([]byte, error) {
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
	data, err := json.Marshal(tokens)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, data, []byte("agent-platform-chatgpt-v1")), nil
}

func (a *api) openTokens(ciphertext []byte) (chatGPTTokens, error) {
	var tokens chatGPTTokens
	key, err := a.credentialKey()
	if err != nil {
		return tokens, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return tokens, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return tokens, err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return tokens, errors.New("invalid credential ciphertext")
	}
	data, err := gcm.Open(nil, ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():], []byte("agent-platform-chatgpt-v1"))
	if err != nil {
		return tokens, errors.New("invalid credential ciphertext")
	}
	if err = json.Unmarshal(data, &tokens); err != nil {
		return tokens, errors.New("invalid credential record")
	}
	return tokens, nil
}

func (a *api) startChatGPT(w http.ResponseWriter, r *http.Request) {
	if _, err := a.credentialKey(); err != nil {
		writeError(w, 503, "chatgpt_key_unavailable")
		return
	}
	listen := a.cfg.ListenAddr
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	parsed, err := url.Parse("http://" + listen)
	if err != nil || parsed.Hostname() != "127.0.0.1" {
		writeError(w, 400, "loopback_callback_required")
		return
	}
	state, err := randomURLToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	nonce, err := randomURLToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	verifier, err := randomURLToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	pending := oauthPending{verifier: verifier, nonce: nonce, clientID: "dynamic_agent_client", redirect: "http://" + listen + "/v1/chatgpt/callback", created: time.Now()}
	var existingClient, existingHost string
	err = a.db.QueryRow(r.Context(), `SELECT client_id,host_id FROM chatgpt_connections WHERE id='default'`).Scan(&existingClient, &existingHost)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 500, "storage_error")
		return
	}
	if err == nil {
		pending.clientID, pending.hostID = existingClient, existingHost
	} else {
		id, err := randomID()
		if err != nil {
			writeError(w, 500, "id_error")
			return
		}
		pending.hostID = "urn:uuid:" + id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
	}
	challenge := sha256.Sum256([]byte(verifier))
	params := url.Values{"client_id": {pending.clientID}, "ext_agent_host_id": {pending.hostID}, "response_type": {"code"}, "redirect_uri": {pending.redirect}, "scope": {chatGPTScope}, "resource": {chatGPTResource}, "state": {state}, "nonce": {nonce}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}}
	if pending.clientID == "dynamic_agent_client" {
		params.Set("agent_name_hint", "Agent Platform")
	}
	a.oauthMu.Lock()
	for key, item := range a.oauthPending {
		if time.Since(item.created) > 10*time.Minute {
			delete(a.oauthPending, key)
		}
	}
	a.oauthPending[state] = pending
	a.oauthMu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]string{"authorizationUrl": a.oauthURL("authorize") + "?" + params.Encode()})
}

func (a *api) finishChatGPT(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	a.oauthMu.Lock()
	pending, found := a.oauthPending[state]
	delete(a.oauthPending, state)
	a.oauthMu.Unlock()
	if !found || time.Since(pending.created) > 10*time.Minute {
		writeError(w, 400, "invalid_oauth_state")
		return
	}
	if r.URL.Query().Get("error") != "" {
		writeError(w, 400, "oauth_declined")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		writeError(w, 400, "missing_oauth_code")
		return
	}
	clientID := r.URL.Query().Get("client_id")
	if pending.clientID == "dynamic_agent_client" {
		if !strings.HasPrefix(clientID, "oaiapp_") {
			writeError(w, 400, "invalid_client_id")
			return
		}
	} else if clientID != "" && clientID != pending.clientID {
		writeError(w, 400, "client_id_mismatch")
		return
	} else {
		clientID = pending.clientID
	}
	tokens, err := a.exchangeTokens(r.Context(), url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {code}, "code_verifier": {pending.verifier}, "redirect_uri": {pending.redirect}, "resource": {chatGPTResource}})
	if err != nil {
		writeError(w, 502, "oauth_exchange_failed")
		return
	}
	if tokens.AccessToken == "" || tokens.RefreshToken == "" || !hasScope(tokens.Scope, "chatgpt.tokens.use.direct") {
		writeError(w, 403, "chatgpt_plan_permission_required")
		return
	}
	subject, email, err := a.verifyIdentity(r.Context(), tokens.IDToken, clientID, pending.nonce)
	if err != nil {
		writeError(w, 403, "invalid_identity_token")
		return
	}
	sealed, err := a.sealTokens(tokens)
	if err != nil {
		writeError(w, 500, "credential_store_unavailable")
		return
	}
	expiry := time.Now().UTC().Add(time.Duration(tokens.ExpiresIn) * time.Second)
	command, err := a.db.Exec(r.Context(), `INSERT INTO chatgpt_connections(id,client_id,host_id,subject,email,scopes,token_ciphertext,expires_at,revision) VALUES('default',$1,$2,$3,$4,$5,$6,$7,1) ON CONFLICT(id) DO UPDATE SET client_id=EXCLUDED.client_id,host_id=EXCLUDED.host_id,subject=EXCLUDED.subject,email=EXCLUDED.email,scopes=EXCLUDED.scopes,token_ciphertext=EXCLUDED.token_ciphertext,expires_at=EXCLUDED.expires_at,connected=true,revision=chatgpt_connections.revision+1,updated_at=now() WHERE chatgpt_connections.subject=EXCLUDED.subject`, clientID, pending.hostID, subject, email, strings.Fields(tokens.Scope), sealed, expiry)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if command.RowsAffected() != 1 {
		writeError(w, 409, "chatgpt_account_mismatch")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, "<!doctype html><title>Agent Platform</title><p>ChatGPT connection saved. You can close this tab.</p>")
}

func hasScope(scopes, expected string) bool {
	for _, scope := range strings.Fields(scopes) {
		if scope == expected {
			return true
		}
	}
	return false
}

func (a *api) exchangeTokens(ctx context.Context, values url.Values) (chatGPTTokens, error) {
	var tokens chatGPTTokens
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.oauthURL("token"), strings.NewReader(values.Encode()))
	if err != nil {
		return tokens, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := a.oauthHTTP.Do(req)
	if err != nil {
		return tokens, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return tokens, fmt.Errorf("OAuth exchange status %d", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tokens) != nil {
		return tokens, errors.New("invalid token response")
	}
	if tokens.ExpiresIn < 1 {
		return tokens, errors.New("missing token expiry")
	}
	return tokens, nil
}

func (a *api) getChatGPT(w http.ResponseWriter, r *http.Request) {
	var email string
	var expiry time.Time
	var revision int64
	var scopes []string
	var connected bool
	err := a.db.QueryRow(r.Context(), `SELECT email,scopes,expires_at,revision,connected FROM chatgpt_connections WHERE id='default'`).Scan(&email, &scopes, &expiry, &revision, &connected)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "chatgpt_not_connected")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, map[string]any{"email": email, "scopes": scopes, "expiresAt": expiry, "revision": revision, "connected": connected})
}

func (a *api) disconnectChatGPT(w http.ResponseWriter, r *http.Request) {
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback(r.Context())
	var clientID string
	var ciphertext []byte
	err = tx.QueryRow(r.Context(), `SELECT client_id,token_ciphertext FROM chatgpt_connections WHERE id='default' AND connected=true FOR UPDATE`).Scan(&clientID, &ciphertext)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "chatgpt_not_connected")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	tokens, err := a.openTokens(ciphertext)
	if err != nil {
		writeError(w, 500, "credential_store_unavailable")
		return
	}
	confirmed := false
	discoveryReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, a.oauthURL("discovery"), nil)
	if err == nil {
		discoveryResp, requestErr := a.oauthHTTP.Do(discoveryReq)
		if requestErr == nil {
			var document struct {
				RevocationEndpoint string `json:"revocation_endpoint"`
			}
			if discoveryResp.StatusCode == 200 && json.NewDecoder(io.LimitReader(discoveryResp.Body, 1<<20)).Decode(&document) == nil {
				endpoint, parseErr := url.Parse(document.RevocationEndpoint)
				if parseErr == nil && endpoint.Scheme == "https" && endpoint.Hostname() == "auth.openai.com" {
					values := url.Values{"token": {tokens.RefreshToken}, "token_type_hint": {"refresh_token"}, "client_id": {clientID}}
					request, createErr := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint.String(), strings.NewReader(values.Encode()))
					if createErr == nil {
						request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
						response, sendErr := a.oauthHTTP.Do(request)
						if sendErr == nil {
							confirmed = response.StatusCode == 200
							response.Body.Close()
						}
					}
				}
			}
			discoveryResp.Body.Close()
		}
	}
	if _, err = tx.Exec(r.Context(), `UPDATE chatgpt_connections SET connected=false,token_ciphertext=$1,scopes=ARRAY[]::text[],expires_at=now(),revision=revision+1,updated_at=now() WHERE id='default'`, []byte{}); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	writeJSON(w, 200, map[string]bool{"remoteRevocationConfirmed": confirmed})
}

func (a *api) freshChatGPTToken(ctx context.Context) (string, int64, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return "", 0, err
	}
	defer tx.Rollback(ctx)
	var clientID string
	var ciphertext []byte
	var expiry time.Time
	var revision int64
	err = tx.QueryRow(ctx, `SELECT client_id,token_ciphertext,expires_at,revision FROM chatgpt_connections WHERE id='default' AND connected=true FOR UPDATE`).Scan(&clientID, &ciphertext, &expiry, &revision)
	if err != nil {
		return "", 0, errors.New("ChatGPT connection unavailable")
	}
	tokens, err := a.openTokens(ciphertext)
	if err != nil {
		return "", 0, err
	}
	if time.Until(expiry) < 2*time.Minute {
		refreshed, err := a.exchangeTokens(ctx, url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {tokens.RefreshToken}, "resource": {chatGPTResource}})
		if err != nil {
			return "", 0, errors.New("ChatGPT refresh failed")
		}
		if refreshed.RefreshToken == "" {
			refreshed.RefreshToken = tokens.RefreshToken
		}
		if refreshed.IDToken == "" {
			refreshed.IDToken = tokens.IDToken
		}
		if refreshed.Scope == "" {
			refreshed.Scope = tokens.Scope
		}
		if !hasScope(refreshed.Scope, "chatgpt.tokens.use.direct") || refreshed.AccessToken == "" {
			return "", 0, errors.New("ChatGPT permission unavailable")
		}
		ciphertext, err = a.sealTokens(refreshed)
		if err != nil {
			return "", 0, err
		}
		expiry = time.Now().UTC().Add(time.Duration(refreshed.ExpiresIn) * time.Second)
		if _, err = tx.Exec(ctx, `UPDATE chatgpt_connections SET token_ciphertext=$1,expires_at=$2,scopes=$3,revision=revision+1,updated_at=now() WHERE id='default'`, ciphertext, expiry, strings.Fields(refreshed.Scope)); err != nil {
			return "", 0, err
		}
		tokens = refreshed
		revision++
	}
	if !hasScope(tokens.Scope, "chatgpt.tokens.use.direct") || tokens.AccessToken == "" {
		return "", 0, errors.New("ChatGPT permission unavailable")
	}
	if err = tx.Commit(ctx); err != nil {
		return "", 0, err
	}
	return tokens.AccessToken, revision, nil
}

func (a *api) verifyIdentity(ctx context.Context, raw, clientID, expectedNonce string) (string, string, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || len(raw) > 65536 {
		return "", "", errors.New("invalid JWT")
	}
	decode := func(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }
	headerBytes, err := decode(parts[0])
	if err != nil {
		return "", "", err
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if json.Unmarshal(headerBytes, &header) != nil || header.Alg != "RS256" || header.Kid == "" {
		return "", "", errors.New("invalid JWT header")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.oauthURL("jwks"), nil)
	if err != nil {
		return "", "", err
	}
	resp, err := a.oauthHTTP.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", "", errors.New("JWKS unavailable")
	}
	var jwks struct {
		Keys []struct{ Kid, Kty, Alg, Use, N, E string } `json:"keys"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&jwks) != nil {
		return "", "", errors.New("invalid JWKS")
	}
	var key *rsa.PublicKey
	for _, item := range jwks.Keys {
		if item.Kid != header.Kid {
			continue
		}
		if key != nil || item.Kty != "RSA" || (item.Alg != "" && item.Alg != "RS256") || (item.Use != "" && item.Use != "sig") {
			return "", "", errors.New("invalid signing key")
		}
		n, nErr := decode(item.N)
		e, eErr := decode(item.E)
		if nErr != nil || eErr != nil || len(e) == 0 || len(e) > 4 {
			return "", "", errors.New("invalid signing key")
		}
		modulus := new(big.Int).SetBytes(n)
		exponent := new(big.Int).SetBytes(e).Int64()
		if modulus.BitLen() < 2048 || exponent < 3 || exponent > 2147483647 || exponent%2 == 0 {
			return "", "", errors.New("invalid signing key")
		}
		key = &rsa.PublicKey{N: modulus, E: int(exponent)}
	}
	if key == nil {
		return "", "", errors.New("unknown signing key")
	}
	signature, err := decode(parts[2])
	if err != nil {
		return "", "", err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return "", "", errors.New("invalid JWT signature")
	}
	claimsBytes, err := decode(parts[1])
	if err != nil {
		return "", "", err
	}
	var claims struct {
		Iss   string          `json:"iss"`
		Aud   json.RawMessage `json:"aud"`
		Sub   string          `json:"sub"`
		Email string          `json:"email"`
		Nonce string          `json:"nonce"`
		Exp   int64           `json:"exp"`
		Iat   int64           `json:"iat"`
	}
	if json.Unmarshal(claimsBytes, &claims) != nil {
		return "", "", errors.New("invalid JWT claims")
	}
	validAudience := false
	var audience string
	if json.Unmarshal(claims.Aud, &audience) == nil {
		validAudience = audience == clientID
	} else {
		var audiences []string
		if json.Unmarshal(claims.Aud, &audiences) == nil {
			for _, item := range audiences {
				if item == clientID {
					validAudience = true
				}
			}
		}
	}
	now := time.Now().Unix()
	if claims.Iss != "https://auth.openai.com" || !validAudience || claims.Sub == "" || claims.Exp <= now-5 || claims.Iat > now+5 || claims.Iat <= 0 || subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(expectedNonce)) != 1 {
		return "", "", errors.New("invalid JWT claims")
	}
	return claims.Sub, claims.Email, nil
}
