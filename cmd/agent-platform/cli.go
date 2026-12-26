package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/spanditime/agent-platform/internal/worker/isolation"
)

type cliConfig struct {
	ServerURL   string
	ProjectID   string
	Credential  string
}

func loadCLIConfig() (cliConfig, error) {
	serverURL := strings.TrimRight(strings.TrimSpace(os.Getenv("AP_SERVER_URL")), "/")
	parsed, err := url.Parse(serverURL)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return cliConfig{}, errors.New("AP_SERVER_URL must be an http(s) URL")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && (parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "localhost")) {
		return cliConfig{}, errors.New("AP_SERVER_URL must use https or loopback http")
	}
	projectID := strings.TrimSpace(os.Getenv("AP_PROJECT_ID"))
	if projectID == "" || !identifierPattern.MatchString(projectID) {
		return cliConfig{}, errors.New("AP_PROJECT_ID required")
	}
	credential := strings.TrimSpace(os.Getenv("AP_MANUAL_CREDENTIAL"))
	if file := strings.TrimSpace(os.Getenv("AP_MANUAL_CREDENTIAL_FILE")); file != "" {
		info, statErr := os.Lstat(file)
		if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return cliConfig{}, errors.New("AP_MANUAL_CREDENTIAL_FILE must be a private regular file")
		}
		data, readErr := os.ReadFile(file)
		if readErr != nil {
			return cliConfig{}, fmt.Errorf("AP_MANUAL_CREDENTIAL_FILE: %w", readErr)
		}
		credential = strings.TrimSpace(string(data))
	}
	if len(credential) != 64 || !hexPattern.MatchString(credential) {
		return cliConfig{}, errors.New("manual development credential required (64-hex token)")
	}
	return cliConfig{ServerURL: serverURL, ProjectID: projectID, Credential: credential}, nil
}

type sandboxLauncher interface {
	Launch(ctx context.Context, profile isolation.Profile, workdir string) (string, error)
	Exec(ctx context.Context, sandboxID string, args []string) (string, string, int, error)
	Stop(ctx context.Context, sandboxID string) error
}

type dockerLauncher struct {
	runtime isolation.Runtime
}

func newDockerLauncher() *dockerLauncher {
	return &dockerLauncher{runtime: &isolation.Docker{HostDaemon: os.Getenv("SBX_DAEMON")}}
}

func (d *dockerLauncher) Launch(ctx context.Context, profile isolation.Profile, workdir string) (string, error) {
	abs, err := filepath.Abs(workdir)
	if err != nil {
		return "", err
	}
	root, err := os.MkdirTemp("", "agent-platform-manual-")
	if err != nil {
		return "", err
	}
	spec := isolation.Spec{Profile: profile, Workspace: abs, AgentHome: filepath.Join(root, "agent-home"), TmpDir: filepath.Join(root, "tmp"), ReadOnly: []string{}}
	if err := spec.Prepare(); err != nil {
		_ = os.RemoveAll(root)
		return "", fmt.Errorf("sandbox profile unavailable: %w", err)
	}
	handle, err := d.runtime.Launch(ctx, spec)
	if err != nil {
		_ = os.RemoveAll(root)
		return "", fmt.Errorf("sandbox backend unavailable: %w", err)
	}
	return handle.ID, nil
}

func (d *dockerLauncher) Exec(ctx context.Context, sandboxID string, args []string) (string, string, int, error) {
	result, err := d.runtime.Exec(ctx, isolation.Handle{ID: sandboxID}, args...)
	if err != nil {
		return result.Stdout, result.Stderr, result.ExitCode, err
	}
	return result.Stdout, result.Stderr, result.ExitCode, nil
}

func (d *dockerLauncher) Stop(ctx context.Context, sandboxID string) error {
	return d.runtime.Stop(ctx, isolation.Handle{ID: sandboxID})
}

type runner struct {
	cfg      cliConfig
	client   *http.Client
	launcher sandboxLauncher
	stdout   io.Writer
	stderr   io.Writer
	workdir  string
}

func (r *runner) request(ctx context.Context, method, path string, body any, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.cfg.ServerURL+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+r.cfg.Credential)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiErr struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &apiErr)
		if apiErr.Error == "" {
			apiErr.Error = resp.Status
		}
		return resp.StatusCode, errors.New(apiErr.Error)
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func (r *runner) printJSON(value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(r.stdout, string(data))
	return err
}

type sessionResponse struct {
	Session map[string]any `json:"session"`
	Profile isolation.Profile `json:"profile"`
	Grants  map[string]any `json:"grants"`
}

func (r *runner) createSession(ctx context.Context, revision, role, workload, title, workdir string) error {
	var created sessionResponse
	if _, err := r.request(ctx, http.MethodPost, "/v1/projects/"+url.PathEscape(r.cfg.ProjectID)+"/manual-sessions", map[string]any{
		"revision": revision, "roleId": role, "workloadKind": workload, "title": title,
	}, &created); err != nil {
		return err
	}
	sessionID, _ := created.Session["id"].(string)
	if sessionID == "" {
		return errors.New("control plane returned no manual session id")
	}
	sandboxID, launchErr := r.launcher.Launch(ctx, created.Profile, workdir)
	if launchErr != nil {
		cleanup := "launch_failed: " + launchErr.Error()
		_, _ = r.request(ctx, http.MethodPost, "/v1/manual-sessions/"+url.PathEscape(sessionID)+"/stop", map[string]any{"cleanupStatus": cleanup}, nil)
		return fmt.Errorf("sandbox launch failed closed: %w", launchErr)
	}
	if _, err := r.request(ctx, http.MethodPost, "/v1/manual-sessions/"+url.PathEscape(sessionID)+"/events", map[string]any{
		"kind": "sandbox", "message": "interactive sandbox launched", "sandboxId": sandboxID, "transition": "running",
	}, nil); err != nil {
		_ = r.launcher.Stop(ctx, sandboxID)
		_, _ = r.request(ctx, http.MethodPost, "/v1/manual-sessions/"+url.PathEscape(sessionID)+"/stop", map[string]any{"cleanupStatus": "event_report_failed"}, nil)
		return err
	}
	return r.printJSON(map[string]any{"sessionId": sessionID, "sandboxId": sandboxID, "profileRevision": created.Profile.Revision, "grants": created.Grants, "manualEvidenceOnly": true})
}

func (r *runner) listSessions(ctx context.Context) error {
	var sessions any
	if _, err := r.request(ctx, http.MethodGet, "/v1/projects/"+url.PathEscape(r.cfg.ProjectID)+"/manual-sessions", nil, &sessions); err != nil {
		return err
	}
	return r.printJSON(sessions)
}

func (r *runner) inspectSession(ctx context.Context, id string) (map[string]any, error) {
	var response struct {
		Session map[string]any `json:"session"`
		Events  []any          `json:"events"`
	}
	if _, err := r.request(ctx, http.MethodGet, "/v1/manual-sessions/"+url.PathEscape(id), nil, &response); err != nil {
		return nil, err
	}
	return map[string]any{"session": response.Session, "events": response.Events}, nil
}

func (r *runner) resumeSession(ctx context.Context, id, sandboxID string) error {
	var response sessionResponse
	if _, err := r.request(ctx, http.MethodPost, "/v1/manual-sessions/"+url.PathEscape(id)+"/resume", map[string]any{"sandboxId": sandboxID}, &response); err != nil {
		return err
	}
	return r.printJSON(map[string]any{"session": response.Session, "grants": response.Grants, "manualEvidenceOnly": true})
}

func (r *runner) execSession(ctx context.Context, id string, args []string) (int, error) {
	inspect, err := r.inspectSession(ctx, id)
	if err != nil {
		return 1, err
	}
	session, _ := inspect["session"].(map[string]any)
	sandboxID, _ := session["sandboxId"].(string)
	if sandboxID == "" {
		return 1, errors.New("manual session has no sandbox to exec into")
	}
	stdout, stderr, exit, execErr := r.launcher.Exec(ctx, sandboxID, args)
	_, _ = fmt.Fprint(r.stdout, stdout)
	_, _ = fmt.Fprint(r.stderr, stderr)
	if execErr != nil {
		return exit, execErr
	}
	return exit, nil
}

func (r *runner) stopSession(ctx context.Context, id string) error {
	inspect, err := r.inspectSession(ctx, id)
	if err != nil {
		return err
	}
	session, _ := inspect["session"].(map[string]any)
	sandboxID, _ := session["sandboxId"].(string)
	cleanup := "no_sandbox"
	if sandboxID != "" {
		if stopErr := r.launcher.Stop(ctx, sandboxID); stopErr != nil {
			cleanup = "cleanup_failed: " + stopErr.Error()
		} else {
			cleanup = "cleanup_ok"
		}
	}
	var response struct {
		Session map[string]any `json:"session"`
	}
	if _, err := r.request(ctx, http.MethodPost, "/v1/manual-sessions/"+url.PathEscape(id)+"/stop", map[string]any{"cleanupStatus": cleanup}, &response); err != nil {
		return err
	}
	return r.printJSON(map[string]any{"session": response.Session, "cleanupStatus": cleanup})
}

func (r *runner) run(ctx context.Context, args []string) error {
	if len(args) < 2 || args[0] != "manual" {
		return errors.New("usage: agent-platform manual <create|ls|inspect|resume|exec|stop> ...")
	}
	sub := args[1]
	rest := args[2:]
	flags := map[string]string{}
	positional := []string{}
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if arg == "--" {
			positional = append(positional, rest[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "--") {
			name := strings.TrimPrefix(arg, "--")
			if name == "help" {
				return errors.New("usage: agent-platform manual create|ls|inspect|resume|exec|stop")
			}
			if i+1 >= len(rest) {
				return fmt.Errorf("flag --%s requires a value", name)
			}
			flags[name] = rest[i+1]
			i++
			continue
		}
		positional = append(positional, arg)
	}
	switch sub {
	case "create":
		revision := flags["revision"]
		if revision == "" {
			return errors.New("manual create requires --revision <commit>")
		}
		role := flags["role"]
		if role == "" {
			role = "developer"
		}
		workload := flags["workload"]
		if workload == "" {
			workload = "development"
		}
		workdir := flags["workspace"]
		if workdir == "" {
			workdir = r.workdir
		}
		return r.createSession(ctx, revision, role, workload, flags["title"], workdir)
	case "ls":
		return r.listSessions(ctx)
	case "inspect":
		if len(positional) < 1 {
			return errors.New("manual inspect requires a session id")
		}
		result, err := r.inspectSession(ctx, positional[0])
		if err != nil {
			return err
		}
		return r.printJSON(result)
	case "resume":
		if len(positional) < 1 {
			return errors.New("manual resume requires a session id")
		}
		return r.resumeSession(ctx, positional[0], flags["sandbox-id"])
	case "exec":
		if len(positional) < 2 {
			return errors.New("manual exec requires a session id and a command after --")
		}
		exit, err := r.execSession(ctx, positional[0], positional[1:])
		if err != nil {
			return err
		}
		if exit != 0 {
			return fmt.Errorf("sandbox command exited %d", exit)
		}
		return nil
	case "stop":
		if len(positional) < 1 {
			return errors.New("manual stop requires a session id")
		}
		return r.stopSession(ctx, positional[0])
	default:
		return fmt.Errorf("unknown manual subcommand %q", sub)
	}
}
