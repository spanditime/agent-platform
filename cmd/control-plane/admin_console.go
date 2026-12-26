package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
)

type setupStep struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Status        string   `json:"status"`
	Prerequisites []string `json:"prerequisites"`
	Detail        string   `json:"detail"`
}

type rawSetupStep struct {
	id, title, status, detail string
	prerequisites             []string
}

func (a *api) setupStatus(w http.ResponseWriter, r *http.Request) {
	steps, err := a.buildSetupStatus(r)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	statusByID := map[string]string{}
	next := "complete"
	complete := true
	for i := range steps {
		step := &steps[i]
		raw := step.status
		if raw != "invalid" && raw != "unavailable" {
			var missing []string
			for _, prerequisite := range step.prerequisites {
				if statusByID[prerequisite] != "complete" {
					missing = append(missing, prerequisite)
				}
			}
			if len(missing) > 0 {
				step.status = "blocked"
				step.detail = "Requires " + strings.Join(missing, ", ")
			}
		}
		statusByID[step.id] = step.status
		if step.status != "complete" {
			complete = false
			if next == "complete" {
				next = step.id
			}
		}
	}
	responseSteps := make([]setupStep, 0, len(steps))
	for _, step := range steps {
		responseSteps = append(responseSteps, setupStep{ID: step.id, Title: step.title, Status: step.status, Prerequisites: step.prerequisites, Detail: step.detail})
	}
	openIssues, err := a.openIssuesSummary(r)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"steps": responseSteps, "nextStep": next, "complete": complete, "openIssues": openIssues})
}

func (a *api) buildSetupStatus(r *http.Request) ([]rawSetupStep, error) {
	ctx := r.Context()
	steps := []rawSetupStep{
		{id: "administrator", title: "Administrator account", prerequisites: []string{}},
		{id: "database", title: "Database and migrations", prerequisites: []string{}},
		{id: "credential-key", title: "Credential-encryption key", prerequisites: []string{"administrator", "database"}},
		{id: "provider", title: "Model provider", prerequisites: []string{"credential-key"}},
		{id: "model", title: "Catalog model", prerequisites: []string{"provider"}},
		{id: "project", title: "Registered project", prerequisites: []string{"model"}},
		{id: "mapping", title: "Project workload mapping", prerequisites: []string{"project", "model"}},
		{id: "worker", title: "Active worker", prerequisites: []string{"mapping"}},
		{id: "sandbox-login", title: "Worker sandbox login", prerequisites: []string{"worker"}},
		{id: "forgejo", title: "Forgejo publication", prerequisites: []string{"worker", "sandbox-login"}},
		{id: "webhook", title: "Signed webhook ingress", prerequisites: []string{"forgejo"}},
	}
	var totalAdmin, enabledAdmin int
	if err := a.db.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE disabled=false) FROM admin_users`).Scan(&totalAdmin, &enabledAdmin); err != nil {
		steps[0].status, steps[0].detail = "unavailable", "Administrator state unavailable"
	} else if totalAdmin == 0 {
		steps[0].status, steps[0].detail = "action_required", "No administrator account exists"
	} else if enabledAdmin == 0 {
		steps[0].status, steps[0].detail = "invalid", "All administrator accounts are disabled"
	} else {
		steps[0].status, steps[0].detail = "complete", "Administrator account exists"
	}
	if err := a.db.Ping(ctx); err != nil {
		steps[1].status, steps[1].detail = "unavailable", "PostgreSQL is not reachable"
	} else {
		steps[1].status, steps[1].detail = "complete", "PostgreSQL is reachable"
	}

	_, keyErr := a.credentialKey()
	keySource := "none"
	if a.cfg.ChatGPTCredentialKey != "" {
		keySource = "environment"
	} else if a.cfg.ChatGPTKeyFile != "" {
		keySource = "control-plane"
	}
	if keyErr == nil {
		steps[2].status, steps[2].detail = "complete", "Credential key configured ("+keySource+")"
	} else if keySource == "none" {
		steps[2].status, steps[2].detail = "unavailable", "No private credential key storage configured"
	} else {
		steps[2].status, steps[2].detail = "action_required", "Credential key not configured"
		if keySource == "environment" {
			steps[2].status, steps[2].detail = "invalid", "Configured credential key is invalid"
		} else if a.cfg.ChatGPTKeyFile != "" {
			if _, statErr := os.Lstat(a.cfg.ChatGPTKeyFile); statErr == nil {
				steps[2].status, steps[2].detail = "invalid", "Credential key file is unreadable or invalid"
			}
		}
	}

	var providerInvalid bool
	providerCount := 0
	rows, err := a.db.Query(ctx, `SELECT id,enabled,key_ciphertext FROM api_providers ORDER BY id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var enabled bool
		var ciphertext []byte
		if err := rows.Scan(&id, &enabled, &ciphertext); err != nil {
			rows.Close()
			return nil, err
		}
		if keyErr == nil {
			if _, openErr := a.openAPIKey(id, ciphertext); openErr != nil {
				providerInvalid = true
			}
		}
		if enabled {
			providerCount++
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	var chatGPTConnected bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM chatgpt_connections WHERE id='default' AND connected=true)`).Scan(&chatGPTConnected); err != nil {
		return nil, err
	}
	switch {
	case providerInvalid:
		steps[3].status, steps[3].detail = "invalid", "A stored provider credential cannot be decrypted"
	case providerCount > 0 || chatGPTConnected:
		steps[3].status, steps[3].detail = "complete", "At least one model provider is connected"
	default:
		steps[3].status, steps[3].detail = "action_required", "No enabled provider is connected"
	}

	var enabledModels, invalidModels int
	modelRows, err := a.db.Query(ctx, `SELECT c.id,c.provider_id,CASE WHEN c.provider_id='chatgpt' THEN $1 ELSE EXISTS(SELECT 1 FROM api_providers p WHERE p.id=c.provider_id AND p.enabled=true) END FROM model_catalog c WHERE c.enabled=true`, chatGPTConnected)
	if err != nil {
		return nil, err
	}
	for modelRows.Next() {
		var id, providerID string
		var providerAvailable bool
		if err := modelRows.Scan(&id, &providerID, &providerAvailable); err != nil {
			modelRows.Close()
			return nil, err
		}
		enabledModels++
		if !providerAvailable {
			invalidModels++
		}
	}
	if err := modelRows.Err(); err != nil {
		modelRows.Close()
		return nil, err
	}
	modelRows.Close()
	switch {
	case invalidModels > 0:
		steps[4].status, steps[4].detail = "invalid", "An enabled model references an unavailable provider"
	case enabledModels > 0:
		steps[4].status, steps[4].detail = "complete", "Enabled catalog model exists"
	default:
		steps[4].status, steps[4].detail = "action_required", "No enabled catalog model is registered"
	}

	var projects int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM projects`).Scan(&projects); err != nil {
		return nil, err
	}
	if projects > 0 {
		steps[5].status, steps[5].detail = "complete", "Project registered"
	} else {
		steps[5].status, steps[5].detail = "action_required", "No project is registered"
	}

	var mappings, invalidMappings int
	err = a.db.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE c.id IS NULL OR c.enabled=false) FROM project_model_mappings m LEFT JOIN model_catalog c ON c.id=m.model_id`).Scan(&mappings, &invalidMappings)
	if err != nil {
		return nil, err
	}
	switch {
	case invalidMappings > 0:
		steps[6].status, steps[6].detail = "invalid", "A project mapping references a disabled or missing model"
	case mappings > 0:
		steps[6].status, steps[6].detail = "complete", "Project workload mapping exists"
	default:
		steps[6].status, steps[6].detail = "action_required", "No project workload mapping is configured"
	}

	var activeWorkers, totalWorkers int
	if err := a.db.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE state='active') FROM workers`).Scan(&totalWorkers, &activeWorkers); err != nil {
		return nil, err
	}
	if activeWorkers > 0 {
		steps[7].status, steps[7].detail = "complete", "At least one worker is active"
	} else if totalWorkers > 0 {
		steps[7].status, steps[7].detail = "action_required", "Workers exist but none is active"
	} else {
		steps[7].status, steps[7].detail = "action_required", "No worker is registered"
	}

	var loginRequiredCount int
	var loginWorkerID, loginMessage string
	if err := a.db.QueryRow(ctx, `SELECT count(*),coalesce(min(id),''),coalesce(min(sandbox_login_message),'') FROM workers WHERE sandbox_login_required=true AND state<>'revoked'`).Scan(&loginRequiredCount, &loginWorkerID, &loginMessage); err != nil {
		return nil, err
	}
	var pendingLoginID, pendingLoginWorker, pendingLoginStatus, pendingLoginCode string
	pendingErr := a.db.QueryRow(ctx, `SELECT id,worker_id,status,user_code FROM worker_sandbox_logins WHERE status IN ('requested','starting','awaiting') ORDER BY created_at DESC LIMIT 1`).Scan(&pendingLoginID, &pendingLoginWorker, &pendingLoginStatus, &pendingLoginCode)
	if pendingErr != nil && !errors.Is(pendingErr, pgx.ErrNoRows) {
		return nil, pendingErr
	}
	switch {
	case pendingLoginID != "":
		detail := fmt.Sprintf("Sandbox login %s for worker %s", pendingLoginStatus, pendingLoginWorker)
		if pendingLoginCode != "" {
			detail += " (code " + pendingLoginCode + ")"
		}
		steps[8].status, steps[8].detail = "action_required", detail
	case loginRequiredCount > 0:
		detail := "Worker " + loginWorkerID + " requires sbx login"
		if loginMessage != "" {
			detail += ": " + loginMessage
		}
		steps[8].status, steps[8].detail = "action_required", detail
	default:
		steps[8].status, steps[8].detail = "complete", "No worker sandbox login is required"
	}

	forgejoParts := []string{a.cfg.ForgejoURL, a.cfg.ForgejoAuthorization, a.cfg.ForgejoCIActor, a.cfg.ForgejoCIContext}
	present := 0
	for _, part := range forgejoParts {
		if part != "" {
			present++
		}
	}
	if present == 0 {
		steps[9].status, steps[9].detail = "action_required", "Forgejo publication is not configured"
	} else if present < len(forgejoParts) {
		steps[9].status, steps[9].detail = "invalid", "Forgejo configuration is incomplete"
	} else if parsed, parseErr := url.Parse(a.cfg.ForgejoURL); parseErr != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		steps[9].status, steps[9].detail = "invalid", "Forgejo URL is invalid"
	} else {
		steps[9].status, steps[9].detail = "complete", "Forgejo publication configuration is present"
	}

	switch {
	case a.cfg.ForgejoWebhookSecret == "":
		steps[10].status, steps[10].detail = "action_required", "Webhook secret is not configured"
	case a.webhookSecretCollision():
		steps[10].status, steps[10].detail = "invalid", "Webhook secret reuses another credential purpose"
	default:
		steps[10].status, steps[10].detail = "complete", "Signed webhook secret is configured"
	}
	return steps, nil
}

func (a *api) webhookSecretCollision() bool {
	secret := a.cfg.ForgejoWebhookSecret
	if secret == "" {
		return false
	}
	for _, other := range []string{a.cfg.AdminToken, a.cfg.AdminPassword, a.cfg.BootstrapSecret, a.cfg.IntegrationToken, a.cfg.ForgejoAuthorization} {
		if other != "" && secret == other {
			return true
		}
	}
	return false
}
