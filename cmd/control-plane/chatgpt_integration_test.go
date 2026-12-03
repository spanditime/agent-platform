package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spanditime/agent-platform/internal/config"
)

func TestPostgresChatGPTBrowserAuth(t *testing.T) {
	databaseURL := os.Getenv("AP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	db, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, _ = db.Exec(context.Background(), `DELETE FROM chatgpt_connections WHERE id='default'`)
	defer db.Exec(context.Background(), `DELETE FROM chatgpt_connections WHERE id='default'`)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var nonce string
	tokenScope := chatGPTScope
	refreshCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if r.FormValue("client_id") != "oaiapp_fixture" {
				t.Errorf("invalid token exchange")
			}
			if r.FormValue("grant_type") == "refresh_token" {
				refreshCalls++
				if r.FormValue("refresh_token") != "secret-refresh" {
					t.Errorf("wrong refresh credential")
				}
				_ = json.NewEncoder(w).Encode(chatGPTTokens{AccessToken: "refreshed-access", RefreshToken: "secret-refresh", Scope: chatGPTScope, ExpiresIn: 3600})
				return
			}
			if r.FormValue("code_verifier") == "" {
				t.Errorf("missing PKCE verifier")
			}
			claims, _ := json.Marshal(map[string]any{"iss": "https://auth.openai.com", "aud": "oaiapp_fixture", "sub": "fixture-subject", "email": "fixture@example.invalid", "nonce": nonce, "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix()})
			header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"fixture-key"}`))
			payload := base64.RawURLEncoding.EncodeToString(claims)
			digest := sha256.Sum256([]byte(header + "." + payload))
			signature, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
			idToken := header + "." + payload + "." + base64.RawURLEncoding.EncodeToString(signature)
			_ = json.NewEncoder(w).Encode(chatGPTTokens{AccessToken: "secret-access", RefreshToken: "secret-refresh", IDToken: idToken, Scope: tokenScope, ExpiresIn: 3600})
		case "/jwks":
			e := big.NewInt(int64(key.PublicKey.E)).Bytes()
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kid": "fixture-key", "kty": "RSA", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(e)}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cfg := config.ControlPlane{ListenAddr: "127.0.0.1:8080", AdminToken: "admin", ChatGPTCredentialKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), ChatGPTAuthorizeURL: server.URL + "/authorize", ChatGPTTokenURL: server.URL + "/token", ChatGPTJWKSURL: server.URL + "/jwks"}
	app := newAPI(db, cfg)
	start := httptest.NewRequest("POST", "/v1/chatgpt/connect", strings.NewReader("{}"))
	start.Header.Set("Authorization", "Bearer admin")
	start.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	app.ServeHTTP(response, start)
	if response.Code != 200 {
		t.Fatalf("start status %d: %s", response.Code, response.Body.String())
	}
	var started struct {
		AuthorizationURL string `json:"authorizationUrl"`
	}
	if err = json.Unmarshal(response.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	authorization, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	state := authorization.Query().Get("state")
	nonce = authorization.Query().Get("nonce")
	if state == "" || nonce == "" || authorization.Query().Get("code_challenge") == "" || authorization.Query().Get("redirect_uri") != "http://127.0.0.1:8080/v1/chatgpt/callback" {
		t.Fatal("incomplete authorization URL")
	}
	callback := httptest.NewRequest("GET", "/v1/chatgpt/callback?state="+url.QueryEscape(state)+"&code=fixture-code&client_id=oaiapp_fixture", nil)
	response = httptest.NewRecorder()
	app.ServeHTTP(response, callback)
	if response.Code != 200 {
		t.Fatalf("callback status %d: %s", response.Code, response.Body.String())
	}
	var ciphertext []byte
	if err = db.QueryRow(context.Background(), `SELECT token_ciphertext FROM chatgpt_connections WHERE id='default'`).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, []byte("secret-access")) || bytes.Contains(ciphertext, []byte("secret-refresh")) {
		t.Fatal("stored plaintext credential")
	}
	get := httptest.NewRequest("GET", "/v1/chatgpt/connection", nil)
	get.Header.Set("Authorization", "Bearer admin")
	response = httptest.NewRecorder()
	app.ServeHTTP(response, get)
	if response.Code != 200 || strings.Contains(response.Body.String(), "secret-access") || strings.Contains(response.Body.String(), "secret-refresh") {
		t.Fatalf("unsafe connection response: %s", response.Body.String())
	}
	response = httptest.NewRecorder()
	app.ServeHTTP(response, callback)
	if response.Code != 400 {
		t.Fatalf("replayed callback status %d", response.Code)
	}
	tokenScope = "openid profile"
	start = httptest.NewRequest("POST", "/v1/chatgpt/connect", strings.NewReader("{}"))
	start.Header.Set("Authorization", "Bearer admin")
	start.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	app.ServeHTTP(response, start)
	if response.Code != 200 {
		t.Fatalf("second start status %d", response.Code)
	}
	if err = json.Unmarshal(response.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	secondURL, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	nonce = secondURL.Query().Get("nonce")
	callback = httptest.NewRequest("GET", "/v1/chatgpt/callback?state="+url.QueryEscape(secondURL.Query().Get("state"))+"&code=fixture-code", nil)
	response = httptest.NewRecorder()
	app.ServeHTTP(response, callback)
	if response.Code != 403 {
		t.Fatalf("missing plan-use scope status %d: %s", response.Code, response.Body.String())
	}
	if _, err := db.Exec(context.Background(), `UPDATE chatgpt_connections SET expires_at=now()-interval '1 minute' WHERE id='default'`); err != nil {
		t.Fatal(err)
	}
	access, revision, err := (&api{db: db, cfg: cfg, oauthHTTP: &http.Client{Timeout: 10 * time.Second}}).freshChatGPTToken(context.Background())
	if err != nil || access != "refreshed-access" || revision != 2 || refreshCalls != 1 {
		t.Fatalf("refresh failed: access=%q revision=%d calls=%d err=%v", access, revision, refreshCalls, err)
	}
	deleteRequest := httptest.NewRequest("DELETE", "/v1/chatgpt/connection", nil)
	deleteRequest.Header.Set("Authorization", "Bearer admin")
	response = httptest.NewRecorder()
	app.ServeHTTP(response, deleteRequest)
	if response.Code != 200 {
		t.Fatalf("sign-out status %d: %s", response.Code, response.Body.String())
	}
	if _, _, err := (&api{db: db, cfg: cfg}).freshChatGPTToken(context.Background()); err == nil {
		t.Fatal("signed-out connection yielded a token")
	}
}

func TestPostgresChatGPTKeyWebSetup(t *testing.T) {
	databaseURL := os.Getenv("AP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("AP_TEST_DATABASE_URL not set")
	}
	db, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, _ = db.Exec(context.Background(), `DELETE FROM chatgpt_connections WHERE id='default'`)
	defer db.Exec(context.Background(), `DELETE FROM chatgpt_connections WHERE id='default'`)
	keyFile := filepath.Join(t.TempDir(), "chatgpt-credential.key")
	if err := os.Chmod(filepath.Dir(keyFile), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := config.ControlPlane{ListenAddr: "127.0.0.1:8080", AdminToken: "admin", ChatGPTKeyFile: keyFile}
	app := newAPI(db, cfg)
	call := func(method, path, token, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	if got := call("POST", "/v1/chatgpt/credential-key", "wrong", `{"action":"generate"}`).Code; got != 401 {
		t.Fatalf("unauthorized key setup %d", got)
	}
	if got := call("GET", "/settings/chatgpt", "", ""); got.Code != 200 {
		t.Fatalf("settings page %d", got.Code)
	}
	if got := call("POST", "/v1/chatgpt/credential-key", "admin", `{"action":"generate"}`); got.Code != 201 || strings.Contains(got.Body.String(), "key\":") {
		t.Fatalf("key generation response %d: %s", got.Code, got.Body.String())
	}
	info, err := os.Stat(keyFile)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("key file mode: %v %v", info, err)
	}
	key, err := (&api{cfg: cfg}).credentialKey()
	if err != nil || len(key) != 32 {
		t.Fatalf("saved key unavailable: %v", err)
	}
	if got := call("POST", "/v1/chatgpt/credential-key", "admin", `{"action":"generate"}`).Code; got != 409 {
		t.Fatalf("key replacement status %d", got)
	}
	sealed, err := (&api{cfg: cfg}).sealTokens(chatGPTTokens{AccessToken: "fixture-access", RefreshToken: "fixture-refresh"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(context.Background(), `INSERT INTO chatgpt_connections(id,client_id,host_id,subject,email,scopes,token_ciphertext,expires_at,revision) VALUES('default','oaiapp_fixture','fixture','fixture','fixture@example.invalid',ARRAY['chatgpt.tokens.use.direct'],$1,now()+interval '1 hour',1)`, sealed)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(keyFile); err != nil {
		t.Fatal(err)
	}
	app = newAPI(db, cfg)
	if got := call("POST", "/v1/chatgpt/credential-key", "admin", `{"action":"generate"}`).Code; got != 409 {
		t.Fatalf("generation over encrypted connection %d", got)
	}
	wrong := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32))
	if got := call("POST", "/v1/chatgpt/credential-key", "admin", `{"action":"import","key":"`+wrong+`"}`).Code; got != 400 {
		t.Fatalf("wrong recovery key %d", got)
	}
	correct := base64.StdEncoding.EncodeToString(key)
	if got := call("POST", "/v1/chatgpt/credential-key", "admin", `{"action":"import","key":"`+correct+`"}`); got.Code != 201 {
		t.Fatalf("correct recovery key %d: %s", got.Code, got.Body.String())
	}
	status := call("GET", "/v1/chatgpt/credential-key", "admin", "")
	if status.Code != 200 || !strings.Contains(status.Body.String(), `"configured":true`) || strings.Contains(status.Body.String(), correct) {
		t.Fatalf("unsafe key status %d: %s", status.Code, status.Body.String())
	}
}
