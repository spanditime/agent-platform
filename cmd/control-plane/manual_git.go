package main

import (
	"bytes"
	"crypto/sha256"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// proxyManualGit brokers Git smart HTTP for a manual session. It authenticates
// with the session's short-lived git grant, uses the server-held Forgejo
// credential and permits pushes only to the session's manual feature branch.
func (a *api) proxyManualGit(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || len(auth) != len("Bearer ")+64 {
		writeError(w, 401, "unauthorized")
		return
	}
	hash := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
	sessionID := r.PathValue("id")
	var repositoryURL, projectID string
	var sealedForgejo []byte
	err := a.db.QueryRow(r.Context(), `SELECT p.repository_url,p.id,c.forgejo_authorization_ciphertext FROM manual_sessions s JOIN projects p ON p.id=s.project_id LEFT JOIN project_manual_connections c ON c.project_id=p.id WHERE s.id=$1 AND s.git_token_hash=$2 AND s.inference_token_expires_at>now() AND s.state NOT IN ('terminated','failed')`, sessionID, hash[:]).Scan(&repositoryURL, &projectID, &sealedForgejo)
	if err != nil {
		writeError(w, 403, "git_grant_unavailable")
		return
	}
	repository, err := url.Parse(repositoryURL)
	base, baseErr := url.Parse(a.cfg.ForgejoURL)
	if err != nil || baseErr != nil || repository.Host != base.Host || repository.Scheme != base.Scheme || base.Host == "" {
		writeError(w, 503, "forgejo_unavailable")
		return
	}
	authorization := a.cfg.ForgejoAuthorization
	if len(sealedForgejo) > 0 {
		if secret, openErr := a.openManualSecret(projectID, sealedForgejo); openErr == nil && secret != "" {
			authorization = secret
		}
	}
	if authorization == "" {
		writeError(w, 503, "forgejo_unavailable")
		return
	}
	path := strings.TrimPrefix(r.PathValue("path"), "/")
	repoPath := strings.Trim(repository.Path, "/")
	if !strings.HasPrefix(path, repoPath+"/") {
		writeError(w, 403, "wrong_repository")
		return
	}
	suffix := strings.TrimPrefix(path, repoPath)
	service := r.URL.Query().Get("service")
	switch {
	case r.Method == http.MethodGet && suffix == "/info/refs" && (service == "git-upload-pack" || service == "git-receive-pack") && len(r.URL.Query()) == 1:
	case r.Method == http.MethodPost && suffix == "/git-upload-pack" && r.URL.RawQuery == "":
	case r.Method == http.MethodPost && suffix == "/git-receive-pack" && r.URL.RawQuery == "":
		prefix, remainder, valid := readPushPrefix(r.Body, "refs/heads/manual/"+sessionID)
		if !valid {
			writeError(w, 403, "protected_branch_push")
			return
		}
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(prefix), remainder))
	default:
		writeError(w, 403, "git_operation_forbidden")
		return
	}
	target := *repository
	target.Path = strings.TrimRight(repository.Path, "/") + suffix
	target.RawQuery = r.URL.RawQuery
	upstream, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), r.Body)
	if err != nil {
		writeError(w, 500, "git_request_error")
		return
	}
	upstream.Header.Set("Authorization", authorization)
	for _, key := range []string{"Content-Type", "Git-Protocol", "User-Agent"} {
		if value := r.Header.Get(key); value != "" {
			upstream.Header.Set(key, value)
		}
	}
	client := &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(upstream)
	if err != nil {
		writeError(w, 502, "git_upstream_unavailable")
		return
	}
	defer response.Body.Close()
	for _, key := range []string{"Content-Type", "Cache-Control", "Git-Protocol"} {
		if value := response.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
}
