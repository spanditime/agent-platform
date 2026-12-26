package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	mathrand "math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spanditime/agent-platform/internal/adapters/opencode"
	"github.com/spanditime/agent-platform/internal/domain/agentpolicy"
	"github.com/spanditime/agent-platform/internal/domain/projectexecution"
	"github.com/spanditime/agent-platform/internal/worker/isolation"
	"github.com/spanditime/agent-platform/internal/worker/secretboundary"
	"github.com/spanditime/agent-platform/internal/worker/workspace"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logger.Error("worker failed", "error", err)
		os.Exit(1)
	}
}

type claim struct {
	JobID                       string                                   `json:"jobId"`
	AttemptID                   string                                   `json:"attemptId"`
	FencingToken                int64                                    `json:"fencingToken"`
	BaselineCommit              string                                   `json:"baselineCommit"`
	RepositoryURL               string                                   `json:"repositoryUrl"`
	GitURL                      string                                   `json:"gitURL"`
	GitToken                    string                                   `json:"gitToken"`
	GitCommitName               string                                   `json:"gitCommitName"`
	GitCommitEmail              string                                   `json:"gitCommitEmail"`
	Model                       string                                   `json:"model"`
	ProviderID                  string                                   `json:"providerId"`
	InferenceURL                string                                   `json:"inferenceURL"`
	InferenceToken              string                                   `json:"inferenceToken"`
	RoleID                      string                                   `json:"roleId"`
	RoleRevision                int64                                    `json:"roleRevision"`
	CapabilityRevision          int64                                    `json:"capabilityRevision"`
	ProjectPolicyRevision       int64                                    `json:"projectPolicyRevision"`
	AllowedPaths                []string                                 `json:"allowedPaths"`
	ProtectedPaths              []string                                 `json:"protectedPaths"`
	ProtectedPathAuthorizations []agentpolicy.ProtectedPathAuthorization `json:"protectedPathAuthorizations"`
	Tools                       []string                                 `json:"tools"`
	SecretRefs                  []string                                 `json:"secretRefs"`
	Policies                    struct {
		Work    string `json:"work"`
		Sandbox string `json:"sandbox"`
	} `json:"policies"`
	Runtime    agentpolicy.Runtime `json:"runtime"`
	Definition struct {
		Scope          string               `json:"scope"`
		TestSteps      []testStepDefinition `json:"testSteps"`
		MaxFixAttempts *int                 `json:"maxFixAttempts,omitempty"`
	} `json:"definition"`
}

type testStepDefinition struct {
	Name       string   `json:"name"`
	Command    []string `json:"command"`
	SecretRefs []string `json:"secretRefs"`
}

type testStepResult struct {
	Name        string `json:"name"`
	ExitStatus  int    `json:"exitStatus"`
	Output      string `json:"output"`
	ErrorOutput string `json:"errorOutput"`
}

var claimHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validateClaim(job claim) error {
	if job.JobID == "" || job.AttemptID == "" || job.FencingToken < 1 || job.BaselineCommit == "" || job.RepositoryURL == "" || job.ProviderID == "" || job.Model == "" || job.RoleID == "" || job.RoleRevision < 1 || job.CapabilityRevision < 1 || job.ProjectPolicyRevision < 1 || job.ProtectedPaths == nil || job.AllowedPaths == nil || job.Definition.Scope == "" || !claimHex.MatchString(job.InferenceToken) {
		return errors.New("incomplete worker claim")
	}
	if job.Runtime.Kind != "opencode" || job.Runtime.Version == "" {
		return errors.New("unsupported agent runtime profile")
	}
	if job.Definition.MaxFixAttempts != nil && (*job.Definition.MaxFixAttempts < 0 || *job.Definition.MaxFixAttempts > 100) {
		return errors.New("invalid fix-attempt limit")
	}
	if repository, err := url.Parse(job.RepositoryURL); err == nil && (repository.Scheme == "http" || repository.Scheme == "https") {
		gitURL, gitErr := url.Parse(job.GitURL)
		if gitErr != nil || gitURL.Scheme != "http" || gitURL.Hostname() != "127.0.0.1" || !strings.HasPrefix(gitURL.Path, "/v1/git/"+job.AttemptID+"/") || !claimHex.MatchString(job.GitToken) || job.GitCommitName == "" || job.GitCommitEmail == "" {
			return errors.New("incomplete Git claim")
		}
	}
	u, err := url.Parse(job.InferenceURL)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Path != "/v1/inference/"+job.AttemptID || u.RawQuery != "" || u.User != nil {
		return errors.New("invalid claim inference URL")
	}
	return nil
}

type apiError struct {
	Status int
	Code   string
	Body   string
}

func (e *apiError) Error() string {
	if e.Body != "" {
		return fmt.Sprintf("API %d: %s", e.Status, e.Body)
	}
	return fmt.Sprintf("API %d", e.Status)
}

type client struct {
	base, token string
	http        *http.Client
}

func (c client) request(ctx context.Context, method, path string, body any, output any) (int, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		limited, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		text := strings.TrimSpace(string(limited))
		code := ""
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(limited, &failure) == nil {
			code = failure.Error
		}
		return resp.StatusCode, &apiError{Status: resp.StatusCode, Code: code, Body: text}
	}
	if output != nil && resp.StatusCode != 204 {
		if err := json.NewDecoder(resp.Body).Decode(output); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func (c client) post(ctx context.Context, path string, body any, output any) (int, error) {
	return c.request(ctx, http.MethodPost, path, body, output)
}

func (c client) get(ctx context.Context, path string, output any) (int, error) {
	return c.request(ctx, http.MethodGet, path, nil, output)
}

func transientError(status int, err error) bool {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return apiErr.Status == 429 || apiErr.Status >= 500
	}
	return status == 0 || status == 429 || status >= 500
}

type workerConfig struct {
	baseURL          string
	workerID         string
	tokenFile        string
	executionProfile string
}

var workerUUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func loadWorkerConfig() (workerConfig, error) {
	executionProfile := os.Getenv("AP_EXECUTION_PROFILE")
	if executionProfile != "disposable-fixture" && executionProfile != "docker-sandbox" {
		return workerConfig{}, errors.New("approved execution profile unavailable; supported profiles are docker-sandbox and disposable-fixture")
	}
	base := os.Getenv("AP_CONTROL_PLANE_URL")
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "http" || (parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "localhost") {
		return workerConfig{}, errors.New("disposable fixture requires loopback control-plane URL")
	}
	workerID := os.Getenv("AP_WORKER_ID")
	if workerID == "" || !workerUUIDPattern.MatchString(workerID) {
		return workerConfig{}, errors.New("AP_WORKER_ID must be a worker UUID")
	}
	tokenFile := os.Getenv("AP_WORKER_TOKEN_FILE")
	if tokenFile == "" {
		tokenFile = os.Getenv("AP_WORKER_CREDENTIAL_FILE")
	}
	if tokenFile == "" {
		return workerConfig{}, errors.New("AP_WORKER_TOKEN_FILE required")
	}
	return workerConfig{baseURL: strings.TrimRight(base, "/"), workerID: workerID, tokenFile: tokenFile, executionProfile: executionProfile}, nil
}

func readWorkerToken(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("worker token file unavailable: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("worker token file must be regular and private")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("worker token file unreadable: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if !claimHex.MatchString(token) {
		return "", errors.New("worker token file contains an invalid token")
	}
	return token, nil
}

var (
	errWorkerRevoked  = errors.New("worker revoked")
	errWorkerInactive = errors.New("worker not active")
	errTransient      = errors.New("transient control-plane error")
)

type workerRunner struct {
	cfg            workerConfig
	client         client
	baseDelay      time.Duration
	maxDelay       time.Duration
	sleep          func(context.Context, time.Duration) error
	randFloat      func() float64
	sandboxRuntime isolation.Runtime

	loginMu            sync.Mutex
	activeLogins       map[string]bool
	lastHealthRequired bool
	lastHealthAt       time.Time
	healthInterval     time.Duration
	probeSandboxLogin  func(context.Context) (bool, string)
	runSandboxLogin    func(context.Context, func(string, string, string, string)) error
}

func (r *workerRunner) sandbox() isolation.Runtime {
	if r.sandboxRuntime != nil {
		return r.sandboxRuntime
	}
	return defaultSandboxRuntime()
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (r *workerRunner) delay(attempt int) time.Duration {
	base := r.baseDelay
	if base <= 0 {
		base = 250 * time.Millisecond
	}
	maximum := r.maxDelay
	if maximum <= 0 {
		maximum = 5 * time.Second
	}
	if maximum < base {
		maximum = base
	}
	exponent := attempt - 1
	if exponent < 0 {
		exponent = 0
	}
	if exponent > 30 {
		exponent = 30
	}
	delay := base << exponent
	if delay <= 0 || delay > maximum {
		delay = maximum
	}
	random := r.randFloat
	if random == nil {
		random = mathrand.Float64
	}
	jitter := 0.5 + 0.5*random()
	return time.Duration(float64(delay) * jitter)
}

func (r *workerRunner) wait(ctx context.Context, attempt int) error {
	sleeper := r.sleep
	if sleeper == nil {
		sleeper = sleepContext
	}
	return sleeper(ctx, r.delay(attempt))
}

func (r *workerRunner) register(ctx context.Context) (string, error) {
	path := "/v1/workers/" + url.PathEscape(r.cfg.workerID) + "/register"
	profile := r.cfg.executionProfile
	if profile == "" {
		profile = "disposable-fixture"
	}
	capabilities := map[string]string{"runtime": "opencode", "environment": "nix-flake", "profile": profile}
	for attempt := 1; ; attempt++ {
		var response struct {
			State string `json:"state"`
		}
		status, err := r.client.post(ctx, path, map[string]any{"capabilities": capabilities}, &response)
		if err == nil {
			if response.State == "" {
				return "", errors.New("registration response omitted worker state")
			}
			return response.State, nil
		}
		var apiErr *apiError
		if errors.As(err, &apiErr) && (apiErr.Status == http.StatusUnauthorized || apiErr.Status == http.StatusForbidden) {
			return "", errWorkerRevoked
		}
		if !transientError(status, err) {
			return "", err
		}
		if err := r.wait(ctx, attempt); err != nil {
			return "", err
		}
	}
}

func (r *workerRunner) pollState(ctx context.Context) (string, error) {
	var response struct {
		State string `json:"state"`
	}
	status, err := r.client.get(ctx, "/v1/workers/"+url.PathEscape(r.cfg.workerID)+"/state", &response)
	if err != nil {
		var apiErr *apiError
		if errors.As(err, &apiErr) && (apiErr.Status == http.StatusUnauthorized || apiErr.Status == http.StatusForbidden) {
			return "", errWorkerRevoked
		}
		if transientError(status, err) {
			return "", errTransient
		}
		return "", err
	}
	if response.State == "" {
		return "", errors.New("worker state response omitted state")
	}
	return response.State, nil
}

func (r *workerRunner) claimOnce(ctx context.Context) error {
	path := "/v1/workers/" + url.PathEscape(r.cfg.workerID) + "/claim"
	for attempt := 1; ; attempt++ {
		var job claim
		status, err := r.client.post(ctx, path, map[string]any{}, &job)
		if err == nil {
			if status == http.StatusNoContent {
				return nil
			}
			return executeClaimWithRuntime(ctx, r.client, job, r.sandbox(), sandboxPrefix(r.cfg.workerID))
		}
		var apiErr *apiError
		if errors.As(err, &apiErr) {
			switch apiErr.Status {
			case http.StatusUnauthorized, http.StatusForbidden:
				return errWorkerRevoked
			case http.StatusConflict:
				if apiErr.Code == "worker_not_active" {
					return errWorkerInactive
				}
				return err
			}
		}
		if !transientError(status, err) {
			return err
		}
		if err := r.wait(ctx, attempt); err != nil {
			return err
		}
	}
}

func (r *workerRunner) run(ctx context.Context) error {
	state, err := r.register(ctx)
	if err != nil {
		return err
	}
	r.maintainSandboxHealth(ctx, true)
	r.maintainSandboxLogin(ctx)
	attempt := 1
	for {
		switch state {
		case "active":
			r.maintainSandboxHealth(ctx, false)
			r.maintainSandboxLogin(ctx)
			err := r.claimOnce(ctx)
			if err == nil {
				return nil
			}
			if !errors.Is(err, errWorkerInactive) {
				return err
			}
			if err := r.wait(ctx, attempt); err != nil {
				return err
			}
			attempt++
			next, err := r.pollState(ctx)
			if errors.Is(err, errTransient) {
				continue
			}
			if err != nil {
				return err
			}
			state = next
			if state == "active" {
				attempt = 1
			}
		case "pending", "paused":
			r.maintainSandboxHealth(ctx, false)
			r.maintainSandboxLogin(ctx)
			if err := r.wait(ctx, attempt); err != nil {
				return err
			}
			attempt++
			next, err := r.pollState(ctx)
			if errors.Is(err, errTransient) {
				continue
			}
			if err != nil {
				return err
			}
			state = next
			if state == "active" {
				attempt = 1
			}
		case "revoked":
			return errWorkerRevoked
		default:
			return fmt.Errorf("unexpected worker state %q", state)
		}
	}
}

func run(ctx context.Context) error {
	cfg, err := loadWorkerConfig()
	if err != nil {
		return err
	}
	token, err := readWorkerToken(cfg.tokenFile)
	if err != nil {
		return err
	}
	c := client{base: cfg.baseURL, token: token, http: &http.Client{Timeout: 15 * time.Second}}
	runner := workerRunner{cfg: cfg, client: c}
	return runner.run(ctx)
}

func executeClaim(ctx context.Context, c client, job claim) error {
	return executeClaimWithRuntime(ctx, c, job, defaultSandboxRuntime(), sandboxPrefix(os.Getenv("AP_WORKER_ID")))
}

func executeClaimWithRuntime(ctx context.Context, c client, job claim, runtime isolation.Runtime, ownerPrefix string) error {
	if err := validateClaim(job); err != nil {
		if job.AttemptID != "" && job.FencingToken > 0 {
			completeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, _ = c.post(completeCtx, "/v1/attempts/"+url.PathEscape(job.AttemptID)+"/complete", map[string]any{"fencingToken": job.FencingToken, "exitStatus": 1, "result": map[string]string{"error": "invalid_claim"}}, nil)
		}
		return err
	}
	if runtime == nil {
		runtime = defaultSandboxRuntime()
	}
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				heartbeatCtx, stop := context.WithTimeout(runCtx, 15*time.Second)
				_, err := c.post(heartbeatCtx, "/v1/attempts/"+url.PathEscape(job.AttemptID)+"/heartbeat", map[string]any{"fencingToken": job.FencingToken}, nil)
				stop()
				if err != nil {
					cancelRun()
					return
				}
			}
		}
	}()
	repo, err := url.Parse(job.RepositoryURL)
	if err == nil && repo.Scheme != "" && repo.Scheme != "file" && !(repo.Scheme == "http" && (repo.Hostname() == "127.0.0.1" || repo.Hostname() == "localhost")) {
		err = errors.New("disposable fixture requires local or loopback repository")
	}
	if err == nil && job.Definition.Scope == "" {
		err = errors.New("claimed task lacks scope prompt")
	}
	var root string
	if err == nil {
		root, err = os.MkdirTemp("", "agent-platform-work-")
	}
	if root != "" {
		defer os.RemoveAll(root)
	}
	var work string
	if err == nil {
		cloneURL := job.RepositoryURL
		if job.GitURL != "" {
			cloneURL = job.GitURL
		}
		work, err = workspace.Checkout(runCtx, cloneURL, job.BaselineCommit, root, job.GitToken, c.token)
	}
	var sandboxEvidence map[string]any
	var spec isolation.Spec
	var sandboxTimeout time.Duration
	var executionConfig projectexecution.Config
	if err == nil {
		var profile isolation.Profile
		profile, executionConfig, err = resolveExecutionConfig(work)
		if err == nil {
			spec, sandboxTimeout, err = buildSandboxSpec(work, root, profile, job)
		}
		if err == nil {
			sandboxEvidence = map[string]any{
				"backend":             profile.Backend,
				"kit":                 profile.Kit,
				"kits":                profile.Kits,
				"profileRevision":     profile.Revision,
				"resourceLimits":      profile.ResourceLimits,
				"negativeChecks":      map[string]bool{},
				"verified":            false,
				"hostDaemonForwarded": os.Getenv("SBX_DAEMON") != "",
			}
			if docker, ok := runtime.(*isolation.Docker); ok && docker.HostDaemon != "" {
				sandboxEvidence["hostDaemonForwarded"] = true
			}
		}
	}
	var handle isolation.Handle
	var sandboxStarted, cleanupRecorded bool
	var secretValues []string
	stopSandbox := func() error {
		if !sandboxStarted || cleanupRecorded {
			return nil
		}
		cleanupCtx, cancelCleanup := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancelCleanup()
		stopErr := runtime.Stop(cleanupCtx, handle)
		cleanupRecorded = true
		cleanup := map[string]any{"stopped": stopErr == nil, "leftover": stopErr != nil}
		if stopErr != nil {
			cleanup["error"] = secretboundary.Redact(stopErr.Error(), secretValues)
		}
		sandboxEvidence["cleanup"] = cleanup
		return stopErr
	}
	if err == nil {
		if reconciler, ok := runtime.(isolation.Reconciler); ok {
			cleaned, reconcileErr := reconciler.Reconcile(runCtx, ownerPrefix)
			if reconcileErr != nil {
				err = fmt.Errorf("sandbox reconcile failed: %w", reconcileErr)
			} else if len(cleaned) > 0 {
				sandboxEvidence["reconciled"] = cleaned
			}
		}
	}
	if err == nil {
		handle, err = runtime.Launch(runCtx, spec)
		if err != nil {
			err = fmt.Errorf("isolation capability failure: %w", err)
		} else {
			sandboxStarted = true
			sandboxEvidence["sandboxId"] = handle.ID
		}
	}
	if err == nil {
		if prober, ok := runtime.(isolation.Prober); ok {
			checks, probeErr := prober.Probe(runCtx, handle, spec)
			if checks != nil {
				sandboxEvidence["negativeChecks"] = checks
			}
			if probeErr != nil {
				err = fmt.Errorf("isolation preflight failed: %w", probeErr)
			} else {
				for name, passed := range checks {
					if !passed {
						err = fmt.Errorf("isolation preflight failed: %s", name)
						break
					}
				}
			}
		}
		if err == nil {
			sandboxEvidence["verified"] = true
		}
	}
	var result any
	var testSteps []testStepResult
	var session *opencode.Session
	var attemptState sessionAttempt
	var captured opencode.Result
	exit := 1
	if err == nil {
		adapter, adapterErr := opencode.New(work, spec.AgentHome, nil)
		if adapterErr != nil {
			err = adapterErr
		} else {
			adapter.Executor = sandboxCommandExecutor(runtime, handle)
			adapter.ReasoningEffort = strings.TrimSpace(os.Getenv("AP_OPENCODE_REASONING_EFFORT"))
			execCtx, cancelExec := context.WithTimeout(runCtx, sandboxTimeout)
			attempt, attemptErr := runAgentSession(execCtx, job, runtime, handle, work, adapter, executionConfig.PreCommit, maxFixAttemptsFor(job, executionConfig))
			attemptState = attempt
			captured = attempt.Result
			session = attempt.Session
			result = captured
			exit = captured.ExitStatus
			err = attemptErr
			if len(attempt.Violations) > 0 {
				err = errors.New("protected-path write guard stopped attempt")
				exit = 1
				result = map[string]any{"error": err.Error(), "baselineCommit": job.BaselineCommit, "changedFiles": attempt.ChangedFiles, "protectedPathViolations": attempt.Violations, "captured": captured}
			} else if err != nil {
				exit = 1
			} else {
				testSteps, secretValues, err = executeTestSteps(execCtx, c, job, runtime, handle, work, spec.TmpDir)
				if err != nil {
					exit = 1
				} else {
					captured.ChangedFiles = attempt.ChangedFiles
					captured.HeadCommit = attempt.HeadCommit
					result = captured
					exit = captured.ExitStatus
				}
			}
			cancelExec()
		}
	}
	if sandboxStarted {
		if stopErr := stopSandbox(); stopErr != nil && err == nil {
			err = fmt.Errorf("sandbox cleanup failed: %w", stopErr)
			exit = 1
		}
	}
	if err == nil {
		if publishErr := publishAttemptBranch(runCtx, work, job, c.token, attemptState.HeadCommit); publishErr != nil {
			err = publishErr
			exit = 1
		} else {
			attemptState.Published = true
			captured.HeadCommit = attemptState.HeadCommit
			captured.ChangedFiles = attemptState.ChangedFiles
			result = captured
			exit = 0
		}
	}
	cancelRun()
	if err != nil {
		reportSandboxLoginFailure(context.Background(), c, err)
		if existing, ok := result.(map[string]any); !ok || existing["protectedPathViolations"] == nil {
			result = map[string]any{"error": secretboundary.Redact(err.Error(), secretValues), "baselineCommit": job.BaselineCommit, "captured": result}
		} else {
			existing["error"] = secretboundary.Redact(err.Error(), secretValues)
		}
		if exit == 0 {
			exit = 1
		}
	}
	sessionID := ""
	sessionEvents := []opencode.SessionEvent{}
	if session != nil {
		sessionID, _, sessionEvents = session.Snapshot()
		_ = session.Terminate()
	}
	sessionState := opencode.SessionCompleted
	switch {
	case captured.Cancelled || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		sessionState = opencode.SessionCancelled
	case err != nil || exit != 0:
		sessionState = opencode.SessionFailed
	}
	captured.SessionID = sessionID
	captured.SessionState = sessionState
	captured.SessionEvents = sessionEvents
	annotations := map[string]any{
		"sessionId":     sessionID,
		"sessionState":  sessionState,
		"sessionEvents": sessionEvents,
		"session":       map[string]any{"id": sessionID, "state": sessionState, "events": sessionEvents},
		"fixAttempts":   attemptState.FixAttempts,
		"preCommit":     attemptState.Checks,
	}
	if session == nil {
		annotations["session"] = nil
	}
	if attemptState.PermanentFailure {
		annotations["permanentFailure"] = true
		annotations["retryable"] = false
		annotations["failureKind"] = attemptState.FailureCode
		annotations["lastError"] = attemptState.LastError
	} else if exit != 0 && !captured.Cancelled && runCtx.Err() == nil {
		// Non-permanent failures (isolation/infrastructure errors) are marked
		// retryable so the control plane retries transient causes with bounded
		// backoff and escalates when the retry limit is reached.
		annotations["retryable"] = true
	}
	if len(attemptState.DirtyFiles) > 0 {
		annotations["dirtyFiles"] = attemptState.DirtyFiles
	}
	if captured.Cancelled {
		annotations["cancelled"] = true
	}
	if attemptState.Published {
		annotations["published"] = true
		annotations["branch"] = "ap-" + job.JobID
	}
	result = mergeResultFields(result, annotations)
	if len(testSteps) > 0 && result != nil {
		result = mergeResultFields(result, map[string]any{"testSteps": testSteps})
	}
	if sandboxEvidence != nil && result != nil {
		result = mergeResultFields(result, map[string]any{"sandbox": sandboxEvidence})
	}
	redactedResult, redactErr := secretboundary.RedactJSON(result, secretValues)
	if redactErr != nil {
		exit = 1
		fallback, _ := secretboundary.RedactJSON(map[string]any{"error": "result_redaction_failed"}, secretValues)
		redactedResult = fallback
	}
	completeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, postErr := c.post(completeCtx, "/v1/attempts/"+url.PathEscape(job.AttemptID)+"/complete", map[string]any{"fencingToken": job.FencingToken, "exitStatus": exit, "result": json.RawMessage(redactedResult)}, nil)
	if postErr != nil {
		return postErr
	}
	return err
}

func requestSecretGrant(ctx context.Context, c client, job claim, name, step string) (string, string, error) {
	var grant struct {
		GrantID    string `json:"grantId"`
		GrantToken string `json:"grantToken"`
	}
	status, err := c.post(ctx, "/v1/attempts/"+url.PathEscape(job.AttemptID)+"/secret-grants", map[string]any{
		"fencingToken": job.FencingToken,
		"name":         name,
		"purpose":      "test-step",
		"step":         step,
	}, &grant)
	if err != nil {
		return "", "", fmt.Errorf("secret grant %s: %w", name, err)
	}
	if status != http.StatusCreated || grant.GrantID == "" || grant.GrantToken == "" {
		return "", "", fmt.Errorf("secret grant %s: incomplete response", name)
	}
	return grant.GrantID, grant.GrantToken, nil
}

func redeemSecretGrant(ctx context.Context, c client, grantID, grantToken string) (string, error) {
	grantClient := c
	grantClient.token = grantToken
	var response struct {
		Value string `json:"value"`
	}
	if _, err := grantClient.post(ctx, "/v1/secret-grants/"+url.PathEscape(grantID)+"/redeem", nil, &response); err != nil {
		return "", fmt.Errorf("secret grant %s redeem: %w", grantID, err)
	}
	if response.Value == "" {
		return "", fmt.Errorf("secret grant %s redeem: empty value", grantID)
	}
	return response.Value, nil
}

func testStepDirName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	value := strings.Trim(b.String(), "-")
	if value == "" {
		return "step"
	}
	return value
}

func secretEnvName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

func sandboxStepEnv(secretFiles map[string]string) map[string]string {
	env := map[string]string{}
	for _, key := range []string{"PATH", "LANG", "LC_ALL", "TMPDIR"} {
		if value := os.Getenv(key); value != "" {
			env[key] = value
		}
	}
	for name, path := range secretFiles {
		env["AP_SECRET_FILE_"+secretEnvName(name)] = path
	}
	return env
}

func executeTestSteps(ctx context.Context, c client, job claim, runtime isolation.Runtime, handle isolation.Handle, work, tmpDir string) ([]testStepResult, []string, error) {
	if len(job.Definition.TestSteps) == 0 {
		return nil, nil, nil
	}
	var results []testStepResult
	var allValues []string
	baseDir := filepath.Join(tmpDir, "secret-boundary")
	for _, step := range job.Definition.TestSteps {
		if len(step.Command) == 0 {
			return results, allValues, fmt.Errorf("test step %q has no approved command", step.Name)
		}
		stepDir := filepath.Join(baseDir, testStepDirName(step.Name))
		if err := os.MkdirAll(stepDir, 0700); err != nil {
			return results, allValues, err
		}
		secretFiles := map[string]string{}
		var stepValues []string
		for _, ref := range step.SecretRefs {
			grantID, grantToken, err := requestSecretGrant(ctx, c, job, ref, step.Name)
			if err != nil {
				os.RemoveAll(stepDir)
				return results, allValues, err
			}
			value, err := redeemSecretGrant(ctx, c, grantID, grantToken)
			if err != nil {
				os.RemoveAll(stepDir)
				return results, append(allValues, stepValues...), err
			}
			stepValues = append(stepValues, value)
			path, err := secretboundary.WritePrivateFile(stepDir, ref, value)
			if err != nil {
				os.RemoveAll(stepDir)
				return results, append(allValues, stepValues...), err
			}
			secretFiles[ref] = path
		}
		runResult, runErr := execInSandbox(ctx, runtime, handle, isolation.ExecOptions{Workdir: work, Env: sandboxStepEnv(secretFiles)}, step.Command...)
		os.RemoveAll(stepDir)
		if runErr == nil && runResult.ExitCode != 0 {
			runErr = fmt.Errorf("exit status %d", runResult.ExitCode)
		}
		redactedOutput := secretboundary.Redact(runResult.Stdout, stepValues)
		redactedError := secretboundary.Redact(runResult.Stderr, stepValues)
		results = append(results, testStepResult{Name: step.Name, ExitStatus: runResult.ExitCode, Output: redactedOutput, ErrorOutput: redactedError})
		allValues = append(allValues, stepValues...)
		if runErr != nil {
			return results, allValues, fmt.Errorf("test step %q failed: %s", step.Name, secretboundary.Redact(runErr.Error(), stepValues))
		}
	}
	return results, allValues, nil
}
