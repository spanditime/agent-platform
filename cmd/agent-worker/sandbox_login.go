package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var (
	loginURLPattern = regexp.MustCompile(`(?i)Open this URL to sign in:\s*(\S+)`)
	userCodePattern = regexp.MustCompile(`(?i)confirmation code is:\s*([A-Za-z0-9-]+)`)
)

// parseSbxDiagnoseAuth interprets `sbx diagnose --format json` output and
// reports whether the host sandbox daemon requires interactive Docker sign-in.
func parseSbxDiagnoseAuth(data []byte) (bool, string) {
	var report struct {
		Checks []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Status  string `json:"status"`
			Message string `json:"message"`
			Hint    string `json:"hint"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return false, ""
	}
	for _, check := range report.Checks {
		if check.ID != "authentication" && !strings.EqualFold(check.Name, "Authentication") {
			continue
		}
		if check.Status == "pass" {
			return false, ""
		}
		message := strings.TrimSpace(check.Message)
		if hint := strings.TrimSpace(check.Hint); hint != "" {
			if message != "" {
				message += "; "
			}
			message += hint
		}
		if message == "" {
			message = "not signed in"
		}
		return true, "sandbox requires Docker sign-in: " + message
	}
	return false, ""
}

func parseSbxLoginLine(line string) (string, string) {
	var loginURL, userCode string
	if match := loginURLPattern.FindStringSubmatch(line); match != nil {
		loginURL = strings.TrimRight(match[1], ".,)")
	}
	if match := userCodePattern.FindStringSubmatch(line); match != nil {
		userCode = match[1]
	}
	return loginURL, userCode
}

// loginRequiredFromError detects sandbox login failures from tool errors.
func loginRequiredFromError(err error) (bool, string) {
	if err == nil {
		return false, ""
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "not signed in") || strings.Contains(lower, "sbx login") || strings.Contains(lower, "not logged in") {
		return true, "sandbox requires Docker sign-in: run sbx login"
	}
	return false, ""
}

func probeSandboxLogin(ctx context.Context) (bool, string) {
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(probeCtx, "sbx", "diagnose", "--format", "json").Output()
	if err != nil {
		return false, ""
	}
	return parseSbxDiagnoseAuth(out)
}

// runSbxLogin runs the interactive device-code login flow. It keeps stdin open
// and reports the device URL/code as soon as they appear on stdout/stderr.
func runSbxLogin(ctx context.Context, report func(status, loginURL, userCode, message string)) error {
	cmd := exec.CommandContext(ctx, "sbx", "login")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer stdin.Close()
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		return err
	}
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_ = pw.Close()
		done <- err
	}()
	var currentURL, currentCode, lastMessage string
	sent := false
	scanner := bufio.NewScanner(pr)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		lastMessage = line
		loginURL, userCode := parseSbxLoginLine(line)
		if loginURL != "" {
			currentURL = loginURL
		}
		if userCode != "" {
			currentCode = userCode
		}
		if loginURL != "" || userCode != "" {
			report("awaiting", currentURL, currentCode, "complete Docker sign-in in your browser, then return")
			sent = true
		}
	}
	waitErr := <-done
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if waitErr != nil {
		if !sent && lastMessage != "" {
			return fmt.Errorf("sbx login failed: %s", lastMessage)
		}
		if lastMessage != "" {
			return fmt.Errorf("sbx login failed: %s", lastMessage)
		}
		return fmt.Errorf("sbx login failed: %w", waitErr)
	}
	return nil
}

func (r *workerRunner) sandboxLoginEnabled() bool {
	return r.cfg.executionProfile == "docker-sandbox"
}

func (r *workerRunner) maintainSandboxHealth(ctx context.Context, force bool) {
	if !r.sandboxLoginEnabled() {
		return
	}
	now := time.Now()
	r.loginMu.Lock()
	interval := r.healthInterval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	if !force && !r.lastHealthAt.IsZero() && now.Sub(r.lastHealthAt) < interval {
		r.loginMu.Unlock()
		return
	}
	r.loginMu.Unlock()
	probe := r.probeSandboxLogin
	if probe == nil {
		probe = probeSandboxLogin
	}
	required, message := probe(ctx)
	if ctx.Err() != nil {
		return
	}
	hc, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	path := "/v1/workers/" + url.PathEscape(r.cfg.workerID) + "/health"
	status, err := r.client.post(hc, path, map[string]any{"sandboxLoginRequired": required, "message": message}, nil)
	if err == nil && status == http.StatusOK {
		r.loginMu.Lock()
		r.lastHealthAt = time.Now()
		r.lastHealthRequired = required
		r.loginMu.Unlock()
	}
}

func (r *workerRunner) maintainSandboxLogin(ctx context.Context) {
	if !r.sandboxLoginEnabled() {
		return
	}
	path := "/v1/workers/" + url.PathEscape(r.cfg.workerID) + "/sandbox-login/pending"
	var response struct {
		Login *struct {
			ID string `json:"id"`
		} `json:"login"`
	}
	hc, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := r.client.get(hc, path, &response); err != nil || response.Login == nil || response.Login.ID == "" {
		return
	}
	loginID := response.Login.ID
	r.loginMu.Lock()
	if r.activeLogins == nil {
		r.activeLogins = map[string]bool{}
	}
	if r.activeLogins[loginID] {
		r.loginMu.Unlock()
		return
	}
	r.activeLogins[loginID] = true
	r.loginMu.Unlock()
	go r.executeSandboxLogin(ctx, loginID)
}

func (r *workerRunner) executeSandboxLogin(ctx context.Context, loginID string) {
	defer func() {
		r.loginMu.Lock()
		delete(r.activeLogins, loginID)
		r.loginMu.Unlock()
	}()
	report := func(status, loginURL, userCode, message string) {
		updateCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		path := "/v1/workers/" + url.PathEscape(r.cfg.workerID) + "/sandbox-login/" + url.PathEscape(loginID) + "/update"
		_, _ = r.client.post(updateCtx, path, map[string]any{"status": status, "loginUrl": loginURL, "userCode": userCode, "message": message}, nil)
	}
	report("starting", "", "", "starting interactive sbx login")
	runner := r.runSandboxLogin
	if runner == nil {
		runner = runSbxLogin
	}
	currentURL, currentCode := "", ""
	err := runner(ctx, func(status, loginURL, userCode, message string) {
		if loginURL != "" {
			currentURL = loginURL
		}
		if userCode != "" {
			currentCode = userCode
		}
		report(status, currentURL, currentCode, message)
	})
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			report("cancelled", currentURL, currentCode, "login cancelled")
			return
		}
		report("failed", currentURL, currentCode, err.Error())
		r.maintainSandboxHealth(ctx, true)
		return
	}
	report("authenticated", currentURL, currentCode, "sbx login completed")
	r.maintainSandboxHealth(ctx, true)
}

// reportSandboxLoginFailure reports a login requirement inferred from an
// attempt failure (for example when sandbox launch fails with "not signed in").
func reportSandboxLoginFailure(ctx context.Context, c client, err error) {
	required, message := loginRequiredFromError(err)
	if !required {
		return
	}
	workerID := strings.TrimSpace(os.Getenv("AP_WORKER_ID"))
	if workerID == "" {
		return
	}
	hc, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, _ = c.post(hc, "/v1/workers/"+url.PathEscape(workerID)+"/health", map[string]any{"sandboxLoginRequired": true, "message": message}, nil)
}
