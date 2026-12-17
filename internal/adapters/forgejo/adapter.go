package forgejo

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Adapter struct {
	BaseURL, Authorization string
	Client                 *http.Client
}
type Pull struct {
	Number         int64  `json:"number"`
	Draft          bool   `json:"draft"`
	Merged         bool   `json:"merged"`
	MergeCommitSHA string `json:"merge_commit_sha"`
	Head           struct {
		SHA string `json:"sha"`
		Ref string `json:"ref"`
	} `json:"head"`
}
type Review struct {
	State    string `json:"state"`
	CommitID string `json:"commit_id"`
	Reviewer *struct {
		Login string `json:"login"`
	} `json:"reviewer"`
}
type Comment struct {
	ID      int64  `json:"id"`
	HTMLURL string `json:"html_url"`
}
type Status struct {
	ID      int64  `json:"id"`
	Context string `json:"context"`
	State   string `json:"status"`
	Creator *struct {
		Login string `json:"login"`
	} `json:"creator"`
	TargetURL string `json:"target_url"`
}
type Protection struct {
	ApplyToAdmins       bool     `json:"apply_to_admins"`
	RequiredApprovals   int      `json:"required_approvals"`
	EnableStatusCheck   bool     `json:"enable_status_check"`
	StatusCheckContexts []string `json:"status_check_contexts"`
}
type Branch struct {
	Name   string `json:"name"`
	Commit struct {
		ID string `json:"id"`
	} `json:"commit"`
}
type ContentEntry struct {
	Type     string `json:"type"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Encoding string `json:"encoding"`
	Content  string `json:"content"`
}

type HTTPError struct {
	StatusCode int
	Message    string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("Forgejo API %d: %s", e.StatusCode, e.Message)
}

func New(base, authorization string) (*Adapter, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return nil, errors.New("invalid Forgejo URL")
	}
	if !strings.HasPrefix(authorization, "token ") && !strings.HasPrefix(authorization, "Basic ") {
		return nil, errors.New("Forgejo API authorization required")
	}
	return &Adapter{BaseURL: strings.TrimRight(base, "/"), Authorization: authorization, Client: &http.Client{Timeout: 15 * time.Second}}, nil
}

func RepositoryFromURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	parts := strings.Split(strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", errors.New("Forgejo repository URL must include owner/repo")
	}
	return url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1]), nil
}

func (a *Adapter) request(ctx context.Context, method, path string, body any, output any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.BaseURL+"/api/v1/repos/"+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", a.Authorization)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return &HTTPError{StatusCode: resp.StatusCode, Message: strings.TrimSpace(string(data))}
	}
	if output != nil {
		return json.NewDecoder(resp.Body).Decode(output)
	}
	return nil
}
func (a *Adapter) CreateDraft(ctx context.Context, repo, base, branch, title string) (Pull, error) {
	var pull Pull
	err := a.request(ctx, http.MethodPost, repo+"/pulls", map[string]any{"base": base, "head": branch, "title": "WIP: " + title}, &pull)
	return pull, err
}
func (a *Adapter) FindByHead(ctx context.Context, repo, branch, sha string) (Pull, bool, error) {
	var found Pull
	count := 0
	for page := 1; page <= 20; page++ {
		var pulls []Pull
		err := a.request(ctx, http.MethodGet, repo+"/pulls?state=all&limit=50&page="+strconv.Itoa(page), nil, &pulls)
		if err != nil {
			return Pull{}, false, err
		}
		for _, pull := range pulls {
			if pull.Head.Ref == branch && pull.Head.SHA == sha {
				found = pull
				count++
			}
		}
		if count > 1 {
			return Pull{}, false, errors.New("ambiguous matching Forgejo PRs")
		}
		if len(pulls) < 50 {
			return found, count == 1, nil
		}
	}
	return Pull{}, false, errors.New("Forgejo PR lookup exceeded safe page limit")
}
func (a *Adapter) Pull(ctx context.Context, repo string, number int64) (Pull, error) {
	var pull Pull
	err := a.request(ctx, http.MethodGet, repo+"/pulls/"+strconv.FormatInt(number, 10), nil, &pull)
	return pull, err
}
func (a *Adapter) Reviews(ctx context.Context, repo string, number int64) ([]Review, error) {
	var reviews []Review
	err := a.request(ctx, http.MethodGet, repo+"/pulls/"+strconv.FormatInt(number, 10)+"/reviews", nil, &reviews)
	return reviews, err
}
func (a *Adapter) Statuses(ctx context.Context, repo, sha string) ([]Status, error) {
	var statuses []Status
	err := a.request(ctx, http.MethodGet, repo+"/statuses/"+url.PathEscape(sha), nil, &statuses)
	return statuses, err
}
func (a *Adapter) Protection(ctx context.Context, repo, branch string) (Protection, error) {
	var protection Protection
	err := a.request(ctx, http.MethodGet, repo+"/branch_protections/"+url.PathEscape(branch), nil, &protection)
	return protection, err
}
func (a *Adapter) CreateIssueComment(ctx context.Context, repo string, number int64, body string) (Comment, error) {
	var comment Comment
	err := a.request(ctx, http.MethodPost, repo+"/issues/"+strconv.FormatInt(number, 10)+"/comments", map[string]string{"body": body}, &comment)
	return comment, err
}

func escapeRepositoryPath(raw string) string {
	parts := strings.Split(strings.Trim(raw, "/"), "/")
	encoded := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			continue
		}
		encoded = append(encoded, url.PathEscape(part))
	}
	return strings.Join(encoded, "/")
}

func (a *Adapter) Branch(ctx context.Context, repo, branch string) (Branch, error) {
	var result Branch
	err := a.request(ctx, http.MethodGet, repo+"/branches/"+url.PathEscape(branch), nil, &result)
	return result, err
}

// Contents lists a repository directory at an exact revision.
func (a *Adapter) Contents(ctx context.Context, repo, path, ref string) ([]ContentEntry, error) {
	var raw json.RawMessage
	requestPath := repo + "/contents/" + escapeRepositoryPath(path) + "?ref=" + url.QueryEscape(ref)
	if err := a.request(ctx, http.MethodGet, requestPath, nil, &raw); err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, errors.New("Forgejo contents path is not a directory")
	}
	var entries []ContentEntry
	if err := json.Unmarshal(trimmed, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// FileContent reads one file at an exact revision. A missing file returns
// found=false, err=nil.
func (a *Adapter) FileContent(ctx context.Context, repo, path, ref string) (string, bool, error) {
	var raw json.RawMessage
	requestPath := repo + "/contents/" + escapeRepositoryPath(path) + "?ref=" + url.QueryEscape(ref)
	if err := a.request(ctx, http.MethodGet, requestPath, nil, &raw); err != nil {
		var httpErr *HTTPError
		if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusNotFound {
			return "", false, nil
		}
		return "", false, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return "", false, errors.New("Forgejo contents path is not a file")
	}
	var entry ContentEntry
	if err := json.Unmarshal(trimmed, &entry); err != nil {
		return "", false, err
	}
	if entry.Type != "" && entry.Type != "file" {
		return "", false, errors.New("Forgejo contents path is not a file")
	}
	if entry.Encoding == "base64" || entry.Content != "" {
		cleaned := strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == ' ' {
				return -1
			}
			return r
		}, entry.Content)
		decoded, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			return "", false, err
		}
		return string(decoded), true, nil
	}
	return "", true, nil
}

// MergePull merges an already human-approved pull request through the
// configured authorized identity, pinned to the reviewed head commit.
func (a *Adapter) MergePull(ctx context.Context, repo string, number int64, head, message string) error {
	return a.request(ctx, http.MethodPost, repo+"/pulls/"+strconv.FormatInt(number, 10)+"/merge", map[string]any{
		"Do":                "merge",
		"head_commit_id":    head,
		"MergeMessageField": message,
	}, nil)
}
