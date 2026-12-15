package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// proxyGit exposes only Git smart HTTP for the repository and branch pinned to
// the active attempt. The service credential never enters the worker process.
func (a *api) proxyGit(w http.ResponseWriter, r *http.Request) {
	grant := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	worker := r.Header.Get("X-Agent-Worker")
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || len(grant) != 64 || len(worker) != 64 {
		writeError(w, 401, "unauthorized")
		return
	}
	grantHash, workerHash := sha256.Sum256([]byte(grant)), sha256.Sum256([]byte(worker))
	var repositoryURL, jobID string
	err := a.db.QueryRow(r.Context(), `SELECT p.repository_url,j.id FROM attempts a JOIN leases l ON l.attempt_id=a.id AND l.expires_at>now() JOIN jobs j ON j.id=a.job_id JOIN task_definitions t ON t.id=j.task_id AND t.revision=j.task_revision JOIN projects p ON p.id=t.project_id JOIN workers w ON w.id=a.worker_id AND w.state='active' WHERE a.id=$1 AND a.state='running' AND a.git_token_hash=$2 AND w.token_hash=$3`, r.PathValue("id"), grantHash[:], workerHash[:]).Scan(&repositoryURL, &jobID)
	if err != nil {
		writeError(w, 403, "git_grant_unavailable")
		return
	}
	repository, err := url.Parse(repositoryURL)
	base, baseErr := url.Parse(a.cfg.ForgejoURL)
	if err != nil || baseErr != nil || repository.Host != base.Host || repository.Scheme != base.Scheme || a.cfg.ForgejoAuthorization == "" {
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
		prefix, remainder, valid := readPushPrefix(r.Body, "refs/heads/ap-"+jobID)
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
	upstream.Header.Set("Authorization", a.cfg.ForgejoAuthorization)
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

func readPushPrefix(body io.Reader, permittedRef string) ([]byte, io.Reader, bool) {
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

func validGitObjectID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
