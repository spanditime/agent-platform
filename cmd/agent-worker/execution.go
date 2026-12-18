package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spanditime/agent-platform/internal/adapters/opencode"
	"github.com/spanditime/agent-platform/internal/domain/agentpolicy"
	"github.com/spanditime/agent-platform/internal/domain/projectexecution"
	"github.com/spanditime/agent-platform/internal/worker/isolation"
	"github.com/spanditime/agent-platform/internal/worker/workspace"
)

type preCommitCheck struct {
	Command     []string `json:"command"`
	ExitStatus  int      `json:"exitStatus"`
	Output      string   `json:"output,omitempty"`
	ErrorOutput string   `json:"errorOutput,omitempty"`
}

type attemptInspection struct {
	HeadCommit   string
	ChangedFiles []string
	DirtyFiles   []string
	Violations   []agentpolicy.Violation
	Checks       []preCommitCheck
	CheckFailure string
	FailureCode  string
	Failure      string
}

type sessionAttempt struct {
	Result           opencode.Result
	Session          *opencode.Session
	ChangedFiles     []string
	HeadCommit       string
	Violations       []agentpolicy.Violation
	Checks           []preCommitCheck
	DirtyFiles       []string
	FixAttempts      int
	PermanentFailure bool
	FailureCode      string
	LastError        string
	Published        bool
}

func resolveExecutionConfig(work string) (isolation.Profile, projectexecution.Config, error) {
	raw, err := os.ReadFile(filepath.Join(work, "project.yaml"))
	if err != nil {
		return isolation.Profile{}, projectexecution.Config{}, fmt.Errorf("sandbox profile unavailable: %w", err)
	}
	profile, err := isolation.ParseProfile(raw)
	if err != nil {
		return isolation.Profile{}, projectexecution.Config{}, err
	}
	config, err := projectexecution.Parse(raw)
	if err != nil {
		return isolation.Profile{}, projectexecution.Config{}, err
	}
	if profile.Backend == isolation.BackendDockerSandboxes && !config.HasPreCommit() {
		return isolation.Profile{}, projectexecution.Config{}, errors.New("validation.preCommit is required for docker-sandboxes execution")
	}
	return profile, config, nil
}

func configureGitIdentity(ctx context.Context, work string, job claim) error {
	if job.GitCommitName == "" || job.GitCommitEmail == "" {
		return nil
	}
	for _, item := range [][2]string{{"user.name", job.GitCommitName}, {"user.email", job.GitCommitEmail}} {
		command := exec.CommandContext(ctx, "git", "-C", work, "config", "--local", item[0], item[1])
		if output, err := command.CombinedOutput(); err != nil {
			return fmt.Errorf("configure git %s: %w: %s", item[0], err, strings.TrimSpace(string(output)))
		}
	}
	return nil
}

func worktreeStatus(ctx context.Context, work string) ([]string, error) {
	command := exec.CommandContext(ctx, "git", "-C", work, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	return parseStatusZ(output), nil
}

func parseStatusZ(output []byte) []string {
	paths := []string{}
	entries := strings.Split(string(output), "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		status := entry[:2]
		paths = append(paths, entry[3:])
		if status[0] == 'R' || status[0] == 'C' || status[1] == 'R' || status[1] == 'C' {
			if i+1 < len(entries) && entries[i+1] != "" {
				i++
				paths = append(paths, entries[i])
			}
		}
	}
	return paths
}

func changedSinceBaseline(ctx context.Context, work, baseline string) (string, []string, error) {
	headOutput, err := exec.CommandContext(ctx, "git", "-C", work, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", nil, fmt.Errorf("resolve attempt head: %w", err)
	}
	head := strings.TrimSpace(string(headOutput))
	ancestor := exec.CommandContext(ctx, "git", "-C", work, "merge-base", "--is-ancestor", baseline, head)
	if err := ancestor.Run(); err != nil {
		return head, nil, errors.New("attempt head does not descend from baseline")
	}
	diffOutput, err := exec.CommandContext(ctx, "git", "-C", work, "diff", "--name-only", "--no-renames", "-z", baseline, head, "--").Output()
	if err != nil {
		return head, nil, fmt.Errorf("git diff: %w", err)
	}
	paths := []string{}
	for _, entry := range strings.Split(string(diffOutput), "\x00") {
		if entry != "" {
			paths = append(paths, entry)
		}
	}
	if len(paths) == 0 {
		return head, paths, errors.New("attempt produced no committed changes")
	}
	return head, paths, nil
}

func sandboxCheckEnv() map[string]string {
	return sandboxStepEnv(nil)
}

func truncateOutput(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "\n[output truncated]"
}

func runPreCommitChecks(ctx context.Context, runtime isolation.Runtime, handle isolation.Handle, work string, checks [][]string) ([]preCommitCheck, string, error) {
	results := make([]preCommitCheck, 0, len(checks))
	if len(checks) == 0 {
		return results, "", nil
	}
	for _, check := range checks {
		command := append([]string(nil), check...)
		execResult, err := execInSandbox(ctx, runtime, handle, isolation.ExecOptions{Workdir: work, Env: sandboxCheckEnv()}, command...)
		item := preCommitCheck{
			Command:     command,
			ExitStatus:  execResult.ExitCode,
			Output:      truncateOutput(execResult.Stdout, 8192),
			ErrorOutput: truncateOutput(execResult.Stderr, 8192),
		}
		results = append(results, item)
		if err != nil {
			if ctx.Err() != nil {
				return results, "", ctx.Err()
			}
			return results, "", fmt.Errorf("pre-commit command failed to execute: %w", err)
		}
		if execResult.ExitCode != 0 {
			failure := fmt.Sprintf("command %q exited %d", strings.Join(command, " "), execResult.ExitCode)
			if detail := strings.TrimSpace(item.ErrorOutput); detail != "" {
				failure += "\n" + detail
			} else if detail := strings.TrimSpace(item.Output); detail != "" {
				failure += "\n" + detail
			}
			return results, failure, nil
		}
	}
	return results, "", nil
}

func inspectAttempt(ctx context.Context, work string, job claim, runtime isolation.Runtime, handle isolation.Handle, checks [][]string) (attemptInspection, error) {
	inspection := attemptInspection{}
	dirty, err := worktreeStatus(ctx, work)
	if err != nil {
		return inspection, err
	}
	if len(dirty) > 0 {
		inspection.DirtyFiles = dirty
		inspection.FailureCode = "dirty_tree"
		inspection.Failure = "git tree is not clean: " + strings.Join(dirty, ", ")
		return inspection, nil
	}
	head, changed, err := changedSinceBaseline(ctx, work, job.BaselineCommit)
	if err != nil {
		inspection.HeadCommit = head
		if strings.Contains(err.Error(), "no committed changes") {
			inspection.FailureCode = "no_changes"
		} else {
			inspection.FailureCode = "baseline_mismatch"
		}
		inspection.Failure = err.Error()
		return inspection, nil
	}
	inspection.HeadCommit = head
	inspection.ChangedFiles = changed
	inspection.Violations = agentpolicy.EvaluateWorkspacePaths(work, changed, job.AllowedPaths, job.ProtectedPaths, job.ProtectedPathAuthorizations, job.BaselineCommit)
	if len(inspection.Violations) > 0 {
		inspection.FailureCode = "policy_denied"
		inspection.Failure = "protected-path write guard stopped attempt"
		return inspection, nil
	}
	checkResults, failure, err := runPreCommitChecks(ctx, runtime, handle, work, checks)
	inspection.Checks = checkResults
	if err != nil {
		return inspection, err
	}
	if failure != "" {
		inspection.FailureCode = "pre_commit_failed"
		inspection.CheckFailure = failure
		inspection.Failure = "pre-commit validation failed: " + failure
	}
	return inspection, nil
}

func maxFixAttemptsFor(job claim, config projectexecution.Config) int {
	if job.Definition.MaxFixAttempts != nil {
		return *job.Definition.MaxFixAttempts
	}
	return config.MaxFixAttempts
}

func runAgentSession(ctx context.Context, job claim, runtime isolation.Runtime, handle isolation.Handle, work string, adapter *opencode.Adapter, checks [][]string, maxFixAttempts int) (sessionAttempt, error) {
	attempt := sessionAttempt{Result: opencode.Result{BaselineCommit: job.BaselineCommit, ChangedFiles: []string{}}}
	if err := configureGitIdentity(ctx, work, job); err != nil {
		return attempt, err
	}
	modelRef, cleanup, err := adapter.ConfigureClaim(job.ProviderID, job.Model, job.InferenceURL, job.InferenceToken)
	if err != nil {
		return attempt, err
	}
	defer cleanup()
	session, result, startErr := adapter.StartSession(ctx, job.BaselineCommit, modelRef, job.Definition.Scope)
	attempt.Session = session
	attempt.Result = result
	if startErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			attempt.Result.Cancelled = true
			if errors.Is(ctxErr, context.DeadlineExceeded) {
				return attempt, fmt.Errorf("sandbox timeout: %w", ctxErr)
			}
			return attempt, fmt.Errorf("attempt cancelled: %w", ctxErr)
		}
		if errors.Is(startErr, context.Canceled) {
			attempt.Result.Cancelled = true
			return attempt, fmt.Errorf("attempt cancelled: %w", startErr)
		}
		return attempt, startErr
	}
	for {
		inspection, inspectErr := inspectAttempt(ctx, work, job, runtime, handle, checks)
		attempt.Checks = inspection.Checks
		attempt.Violations = inspection.Violations
		attempt.DirtyFiles = inspection.DirtyFiles
		attempt.ChangedFiles = inspection.ChangedFiles
		attempt.HeadCommit = inspection.HeadCommit
		if inspectErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				attempt.Result.Cancelled = true
				if errors.Is(ctxErr, context.DeadlineExceeded) {
					return attempt, fmt.Errorf("sandbox timeout: %w", ctxErr)
				}
				return attempt, fmt.Errorf("attempt cancelled: %w", ctxErr)
			}
			return attempt, inspectErr
		}
		if inspection.FailureCode == "" {
			attempt.Result.ChangedFiles = inspection.ChangedFiles
			attempt.Result.HeadCommit = inspection.HeadCommit
			return attempt, nil
		}
		if inspection.FailureCode != "pre_commit_failed" {
			attempt.PermanentFailure = inspection.FailureCode != "policy_denied"
			attempt.FailureCode = inspection.FailureCode
			attempt.LastError = inspection.Failure
			return attempt, errors.New(inspection.Failure)
		}
		if attempt.FixAttempts >= maxFixAttempts {
			attempt.PermanentFailure = true
			attempt.FailureCode = "fix_limit_reached"
			attempt.LastError = inspection.CheckFailure
			return attempt, fmt.Errorf("pre-commit fix-attempt limit %d reached: %s", maxFixAttempts, inspection.CheckFailure)
		}
		attempt.FixAttempts++
		fixPrompt := fmt.Sprintf("Pre-commit validation failed on fix attempt %d of %d.\nFix the errors, commit the fix in a new commit on the current branch, and leave the git tree clean.\n\n%s", attempt.FixAttempts, maxFixAttempts, inspection.CheckFailure)
		fixResult, fixErr := session.Continue(ctx, fixPrompt)
		attempt.Result = fixResult
		if fixErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				attempt.Result.Cancelled = true
				if errors.Is(ctxErr, context.DeadlineExceeded) {
					return attempt, fmt.Errorf("sandbox timeout: %w", ctxErr)
				}
				return attempt, fmt.Errorf("attempt cancelled: %w", ctxErr)
			}
			if errors.Is(fixErr, context.Canceled) {
				attempt.Result.Cancelled = true
				return attempt, fmt.Errorf("attempt cancelled: %w", fixErr)
			}
			return attempt, fixErr
		}
	}
}

func publishAttemptBranch(ctx context.Context, work string, job claim, workerToken string, head string) error {
	if !claimHex.MatchString(job.GitToken) && (job.GitURL != "" || (job.RepositoryURL != "" && strings.HasPrefix(job.RepositoryURL, "http"))) {
		return errors.New("invalid Git grant for publication")
	}
	if job.JobID == "" || strings.ContainsAny(job.JobID, " \t\r\n~^:?*[\\") || strings.HasPrefix(job.JobID, "/") {
		return errors.New("invalid job identifier for branch publication")
	}
	pushURL := job.GitURL
	var env []string
	if pushURL != "" {
		u, err := url.Parse(pushURL)
		if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || !strings.HasPrefix(u.Path, "/v1/git/"+job.AttemptID+"/") || !claimHex.MatchString(job.GitToken) {
			return errors.New("publication requires attempt-scoped loopback Git broker URL")
		}
		env = workspace.GitGrantEnv(job.GitToken, workerToken)
	} else {
		repository, err := url.Parse(job.RepositoryURL)
		if err != nil || (repository.Scheme != "" && repository.Scheme != "file") {
			return errors.New("local or loopback repository required for publication")
		}
		pushURL = job.RepositoryURL
	}
	command := exec.CommandContext(ctx, "git", "-C", work, "push", pushURL, "HEAD:refs/heads/ap-"+job.JobID)
	if env != nil {
		command.Env = env
	}
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("publish attempt branch: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if head != "" {
		verify := exec.CommandContext(ctx, "git", "-C", work, "rev-parse", "HEAD")
		output, err := verify.Output()
		if err != nil || strings.TrimSpace(string(output)) != head {
			return errors.New("published head did not match reviewed attempt head")
		}
	}
	return nil
}

func resultMap(result any) map[string]any {
	if result == nil {
		return map[string]any{}
	}
	if mapped, ok := result.(map[string]any); ok {
		return mapped
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return map[string]any{}
	}
	var mapped map[string]any
	if json.Unmarshal(raw, &mapped) != nil {
		return map[string]any{}
	}
	return mapped
}

func mergeResultFields(result any, fields map[string]any) map[string]any {
	mapped := resultMap(result)
	for key, value := range fields {
		mapped[key] = value
	}
	return mapped
}
