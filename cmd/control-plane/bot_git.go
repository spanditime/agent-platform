package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type botGitGrant struct {
	BotID         string
	KeyID         string
	ProjectID     string
	Repository    string
	Branch        string
	BranchPattern string
	TokenHash     []byte
	ExpiresAt     time.Time
	BotState      string
	ForgejoUser   string
	KeyRevokedAt  *time.Time
	KeyExpiresAt  *time.Time
	RepositoryURL string
}

func (a *api) botGitProxy(w http.ResponseWriter, r *http.Request) {
	grantID := r.PathValue("grant")
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || len(auth) != len("Bearer ")+64 {
		a.botAudit(r.Context(), "", "", "branch.push", r.Method+" "+r.URL.Path, "", "denied")
		writeError(w, 401, "unauthorized")
		return
	}
	raw := strings.TrimPrefix(auth, "Bearer ")
	hash := sha256.Sum256([]byte(raw))
	var g botGitGrant
	err := a.db.QueryRow(r.Context(), `SELECT g.bot_id,g.key_id,g.project_id,g.repository,g.branch,g.branch_pattern,g.token_hash,g.expires_at,b.state,b.forgejo_user,k.revoked_at,k.expires_at,p.repository_url FROM bot_git_grants g JOIN project_bots b ON b.id=g.bot_id JOIN bot_api_keys k ON k.id=g.key_id JOIN projects p ON p.id=g.project_id WHERE g.id=$1`, grantID).Scan(&g.BotID, &g.KeyID, &g.ProjectID, &g.Repository, &g.Branch, &g.BranchPattern, &g.TokenHash, &g.ExpiresAt, &g.BotState, &g.ForgejoUser, &g.KeyRevokedAt, &g.KeyExpiresAt, &g.RepositoryURL)
	if errors.Is(err, pgx.ErrNoRows) {
		a.botAudit(r.Context(), "", "", "branch.push", "grant", "", "denied")
		writeError(w, 403, "bot_git_grant_unavailable")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	denied := func(code string) {
		a.botAudit(r.Context(), g.BotID, g.ProjectID, "branch.push", g.Repository+":"+g.Branch, grantID, "denied")
		writeError(w, 403, code)
	}
	if subtle.ConstantTimeCompare(hash[:], g.TokenHash) != 1 {
		denied("bot_git_grant_unavailable")
		return
	}
	if !g.ExpiresAt.After(time.Now().UTC()) {
		denied("bot_git_grant_expired")
		return
	}
	if g.BotState != "active" || g.KeyRevokedAt != nil || (g.KeyExpiresAt != nil && !g.KeyExpiresAt.After(time.Now().UTC())) {
		denied("bot_git_grant_unavailable")
		return
	}
	repository, err := url.Parse(g.RepositoryURL)
	base, baseErr := url.Parse(a.cfg.ForgejoURL)
	if err != nil || baseErr != nil || base.Host == "" || repository.Scheme != base.Scheme || repository.Host != base.Host || repository.User != nil || repository.RawQuery != "" || repository.Fragment != "" {
		denied("forgejo_unavailable")
		return
	}
	path := strings.TrimPrefix(r.PathValue("path"), "/")
	repoPath := strings.Trim(repository.Path, "/")
	if !strings.HasPrefix(path, repoPath+"/") {
		a.botAudit(r.Context(), g.BotID, g.ProjectID, "branch.push", "wrong-repository", grantID, "denied")
		writeError(w, 403, "wrong_repository")
		return
	}
	suffix := strings.TrimPrefix(path, repoPath)
	service := r.URL.Query().Get("service")
	switch {
	case r.Method == http.MethodGet && suffix == "/info/refs" && service == "git-receive-pack" && len(r.URL.Query()) == 1:
	case r.Method == http.MethodPost && suffix == "/git-receive-pack" && r.URL.RawQuery == "":
		prefix, remainder, valid := readPushPrefixForBranch(r.Body, "refs/heads/"+g.Branch)
		if !valid {
			a.botAudit(r.Context(), g.BotID, g.ProjectID, "branch.push", g.Repository+":"+g.Branch, grantID, "denied")
			writeError(w, 403, "protected_branch_push")
			return
		}
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(prefix), remainder))
	default:
		a.botAudit(r.Context(), g.BotID, g.ProjectID, "branch.push", g.Repository+":"+g.Branch, grantID, "denied")
		writeError(w, 403, "git_operation_forbidden")
		return
	}
	authorization, err := a.botForgejoAuthorization(r.Context(), g.BotID, g.ForgejoUser)
	if err != nil {
		a.botAudit(r.Context(), g.BotID, g.ProjectID, "branch.push", g.Repository+":"+g.Branch, grantID, "failed")
		writeError(w, 503, "forgejo_unavailable")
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
		a.botAudit(r.Context(), g.BotID, g.ProjectID, "branch.push", g.Repository+":"+g.Branch, grantID, "failed")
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
	outcome := "failed"
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		outcome = "succeeded"
	}
	a.botAudit(r.Context(), g.BotID, g.ProjectID, "branch.push", g.Repository+":"+g.Branch, grantID, outcome)
}

func readPushPrefixForBranch(body io.Reader, permittedRef string) ([]byte, io.Reader, bool) {
	reader := bufio.NewReader(body)
	var prefix bytes.Buffer
	commands := 0
	for prefix.Len() < 64<<10 {
		lengthText := make([]byte, 4)
		if _, err := io.ReadFull(reader, lengthText); err != nil {
			return nil, nil, false
		}
		prefix.Write(lengthText)
		length, err := strconv.ParseUint(string(lengthText), 16, 16)
		if err != nil {
			return nil, nil, false
		}
		if length == 0 {
			return prefix.Bytes(), reader, commands == 1
		}
		if length < 4 || length > 64<<10 || prefix.Len()+int(length)-4 > 64<<10 {
			return nil, nil, false
		}
		packet := make([]byte, int(length)-4)
		if _, err := io.ReadFull(reader, packet); err != nil {
			return nil, nil, false
		}
		prefix.Write(packet)
		line := strings.SplitN(string(packet), "\x00", 2)[0]
		parts := strings.Fields(line)
		if len(parts) != 3 || parts[2] != permittedRef || !validGitObjectID(parts[0]) || !validGitObjectID(parts[1]) || strings.Trim(parts[1], "0") == "" {
			return nil, nil, false
		}
		commands++
	}
	return nil, nil, false
}
