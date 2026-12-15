package main

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spanditime/agent-platform/internal/adapters/forgejo"
	"github.com/spanditime/agent-platform/internal/domain/projectbot"
)

type botProject struct {
	ID            string
	RepositoryURL string
	Repository    string
	StableBranch  string
	BranchPattern string
}

func (a *api) botProjectFor(r *http.Request, projectID string) (botProject, error) {
	var project botProject
	err := a.db.QueryRow(r.Context(), `SELECT p.id,p.repository_url,p.stable_branch FROM projects p WHERE p.id=$1`, projectID).Scan(&project.ID, &project.RepositoryURL, &project.StableBranch)
	if err != nil {
		return project, err
	}
	repository, err := url.Parse(project.RepositoryURL)
	base, baseErr := url.Parse(a.cfg.ForgejoURL)
	if err != nil || baseErr != nil || base.Host == "" || repository.Scheme != base.Scheme || repository.Host != base.Host || repository.User != nil || repository.RawQuery != "" || repository.Fragment != "" {
		return project, errors.New("forgejo repository unavailable")
	}
	repo, err := forgejo.RepositoryFromURL(project.RepositoryURL)
	if err != nil {
		return project, err
	}
	project.Repository = repo
	return project, nil
}

func (a *api) botForgejoFor(r *http.Request, p botPrincipal) (*forgejo.Adapter, error) {
	authorization, err := a.botForgejoAuthorization(r.Context(), p.BotID, p.ForgejoUser)
	if err != nil {
		return nil, err
	}
	return forgejo.New(a.cfg.ForgejoURL, authorization)
}

func (a *api) botBrokerProject(w http.ResponseWriter, r *http.Request, p botPrincipal) (botProject, bool) {
	project, err := a.botProjectFor(r, p.ProjectID)
	if err != nil {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "broker.denied", "project unavailable", "", "denied")
		writeError(w, 503, "forgejo_unavailable")
		return botProject{}, false
	}
	if err := a.db.QueryRow(r.Context(), `SELECT branch_pattern FROM project_bots WHERE id=$1`, p.BotID).Scan(&project.BranchPattern); err != nil {
		writeError(w, 500, "storage_error")
		return botProject{}, false
	}
	return project, true
}

func (a *api) botCreateRequest(w http.ResponseWriter, r *http.Request) {
	p := botFromContext(r)
	var in struct {
		Branch     string `json:"branch"`
		HeadCommit string `json:"headCommit"`
		Title      string `json:"title"`
	}
	if readJSON(w, r, &in) != nil || in.Branch == "" || !commitID.MatchString(in.HeadCommit) || strings.TrimSpace(in.Title) == "" || len(in.Title) > 200 {
		writeError(w, 400, "invalid_request")
		return
	}
	project, ok := a.botBrokerProject(w, r, p)
	if !ok {
		return
	}
	if !projectbot.BranchAllowed(project.BranchPattern, in.Branch) || in.Branch == project.StableBranch {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "request.create", project.Repository+":"+in.Branch, in.HeadCommit, "denied")
		writeError(w, 403, "branch_not_allowed")
		return
	}
	provider, err := a.botForgejoFor(r, p)
	if err != nil {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "request.create", project.Repository+":"+in.Branch, in.HeadCommit, "failed")
		writeError(w, 503, "forgejo_unavailable")
		return
	}
	pull, found, err := provider.FindByHead(r.Context(), project.Repository, in.Branch, in.HeadCommit)
	if err != nil {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "request.create", project.Repository+":"+in.Branch, in.HeadCommit, "failed")
		writeError(w, 502, "forgejo_request_failed")
		return
	}
	created := false
	if !found {
		pull, err = provider.CreateDraft(r.Context(), project.Repository, project.StableBranch, in.Branch, in.Title)
		if err != nil {
			pull, found, _ = provider.FindByHead(r.Context(), project.Repository, in.Branch, in.HeadCommit)
			if !found {
				a.botAudit(r.Context(), p.BotID, p.ProjectID, "request.create", project.Repository+":"+in.Branch, in.HeadCommit, "failed")
				writeError(w, 502, "forgejo_request_failed")
				return
			}
		} else {
			created = true
		}
	}
	if pull.Number < 1 || pull.Head.SHA != in.HeadCommit || (created && !pull.Draft) {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "request.create", project.Repository+":"+in.Branch, in.HeadCommit, "failed")
		writeError(w, 409, "published_head_or_draft_mismatch")
		return
	}
	target := project.Repository + "#" + strconv.FormatInt(pull.Number, 10)
	a.botAudit(r.Context(), p.BotID, p.ProjectID, "request.create", target, in.HeadCommit, "succeeded")
	status := 200
	if created {
		status = 201
	}
	writeJSON(w, status, map[string]any{"projectId": p.ProjectID, "botId": p.BotID, "pullRequestNumber": pull.Number, "branch": in.Branch, "headCommit": in.HeadCommit, "draft": pull.Draft})
}

func (a *api) botCreatePushGrant(w http.ResponseWriter, r *http.Request) {
	p := botFromContext(r)
	var in struct {
		Branch     string `json:"branch"`
		TTLSeconds *int   `json:"ttlSeconds"`
	}
	if readJSON(w, r, &in) != nil || in.Branch == "" {
		writeError(w, 400, "invalid_push_grant")
		return
	}
	ttl := 300
	if in.TTLSeconds != nil {
		if *in.TTLSeconds < 1 || *in.TTLSeconds > 900 {
			writeError(w, 400, "invalid_push_grant")
			return
		}
		ttl = *in.TTLSeconds
	}
	project, ok := a.botBrokerProject(w, r, p)
	if !ok {
		return
	}
	if !projectbot.BranchAllowed(project.BranchPattern, in.Branch) || in.Branch == project.StableBranch {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "branch.push_grant", project.Repository+":"+in.Branch, "", "denied")
		writeError(w, 403, "branch_not_allowed")
		return
	}
	listen := a.cfg.ListenAddr
	if listen == "" {
		listen = "127.0.0.1:8080"
	}
	token, hash, err := workerToken()
	if err != nil {
		writeError(w, 500, "token_error")
		return
	}
	grantID, err := randomID()
	if err != nil {
		writeError(w, 500, "id_error")
		return
	}
	expiresAt := time.Now().UTC().Add(time.Duration(ttl) * time.Second)
	_, err = a.db.Exec(r.Context(), `INSERT INTO bot_git_grants(id,bot_id,key_id,project_id,repository,branch,branch_pattern,token_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, grantID, p.BotID, p.KeyID, p.ProjectID, project.Repository, in.Branch, project.BranchPattern, hash, expiresAt)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	gitURL := "http://" + listen + "/v1/bot-git/" + grantID + repositoryPath(project.RepositoryURL)
	a.botAudit(r.Context(), p.BotID, p.ProjectID, "branch.push_grant", project.Repository+":"+in.Branch, grantID, "succeeded")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"grantId": grantID, "gitToken": token, "gitURL": gitURL, "projectId": p.ProjectID, "repository": project.Repository, "branch": in.Branch, "branchPattern": project.BranchPattern, "expiresAt": expiresAt})
}

func (a *api) botCreateComment(w http.ResponseWriter, r *http.Request) {
	p := botFromContext(r)
	var in struct {
		TargetType string `json:"targetType"`
		Number     int64  `json:"number"`
		Body       string `json:"body"`
	}
	if in.TargetType == "" {
		in.TargetType = "pull"
	}
	if readJSON(w, r, &in) != nil || (in.TargetType != "pull" && in.TargetType != "issue") || in.Number < 1 || strings.TrimSpace(in.Body) == "" || len(in.Body) > 10000 {
		writeError(w, 400, "invalid_comment")
		return
	}
	project, ok := a.botBrokerProject(w, r, p)
	if !ok {
		return
	}
	provider, err := a.botForgejoFor(r, p)
	if err != nil {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "comment.create", project.Repository+"#"+strconv.FormatInt(in.Number, 10), "", "failed")
		writeError(w, 503, "forgejo_unavailable")
		return
	}
	if in.TargetType == "pull" {
		if _, err = provider.Pull(r.Context(), project.Repository, in.Number); err != nil {
			a.botAudit(r.Context(), p.BotID, p.ProjectID, "comment.create", project.Repository+"#"+strconv.FormatInt(in.Number, 10), "", "failed")
			writeError(w, 404, "pull_request_not_found")
			return
		}
	}
	comment, err := provider.CreateIssueComment(r.Context(), project.Repository, in.Number, in.Body)
	if err != nil {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "comment.create", project.Repository+"#"+strconv.FormatInt(in.Number, 10), "", "failed")
		writeError(w, 502, "forgejo_comment_failed")
		return
	}
	target := project.Repository + "#" + strconv.FormatInt(in.Number, 10)
	a.botAudit(r.Context(), p.BotID, p.ProjectID, "comment.create", target, strconv.FormatInt(comment.ID, 10), "succeeded")
	writeJSON(w, 201, map[string]any{"id": comment.ID, "number": in.Number, "targetType": in.TargetType, "url": comment.HTMLURL})
}

func (a *api) botReadPull(w http.ResponseWriter, r *http.Request) {
	p := botFromContext(r)
	number, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	if err != nil || number < 1 {
		writeError(w, 400, "invalid_pull_request")
		return
	}
	project, ok := a.botBrokerProject(w, r, p)
	if !ok {
		return
	}
	provider, err := a.botForgejoFor(r, p)
	if err != nil {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "review.read", project.Repository+"#"+strconv.FormatInt(number, 10), "", "failed")
		writeError(w, 503, "forgejo_unavailable")
		return
	}
	pull, err := provider.Pull(r.Context(), project.Repository, number)
	if err != nil {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "review.read", project.Repository+"#"+strconv.FormatInt(number, 10), "", "failed")
		writeError(w, 404, "pull_request_not_found")
		return
	}
	reviews, err := provider.Reviews(r.Context(), project.Repository, number)
	if err != nil {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "review.read", project.Repository+"#"+strconv.FormatInt(number, 10), "", "failed")
		writeError(w, 502, "forgejo_review_observation_failed")
		return
	}
	statuses, err := provider.Statuses(r.Context(), project.Repository, pull.Head.SHA)
	if err != nil {
		a.botAudit(r.Context(), p.BotID, p.ProjectID, "review.read", project.Repository+"#"+strconv.FormatInt(number, 10), "", "failed")
		writeError(w, 502, "forgejo_status_observation_failed")
		return
	}
	target := project.Repository + "#" + strconv.FormatInt(number, 10)
	a.botAudit(r.Context(), p.BotID, p.ProjectID, "review.read", target, pull.Head.SHA, "succeeded")
	writeJSON(w, 200, map[string]any{"projectId": p.ProjectID, "botId": p.BotID, "pull": pull, "reviews": reviews, "statuses": statuses})
}
