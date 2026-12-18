package opencode

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSessionStartResumeEventsAndState(t *testing.T) {
	bin := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "args.log")
	script := `#!/bin/sh
printf '%s\n' "$@" >> "` + logPath + `"
case "$*" in
  *"--version"*) echo 'opencode v2.4.1'; exit 0 ;;
  *"--help"*) echo '--format --standalone --model --agent'; exit 0 ;;
esac
echo '{"type":"step_start","sessionID":"ses_fixture"}'
echo '{"type":"text","sessionID":"ses_fixture"}'
`
	writeExecutable(t, filepath.Join(bin, "nix"), script)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	adapter, err := New(t.TempDir(), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	session, result, err := adapter.StartSession(context.Background(), strings.Repeat("a", 40), "local/coder", "initial prompt")
	if err != nil {
		t.Fatal(err)
	}
	if result.SessionID != "ses_fixture" || result.SessionState != SessionCompleted || session.ID != "ses_fixture" {
		t.Fatalf("start result = %+v", result)
	}
	if len(result.SessionEvents) != 2 || result.SessionEvents[0].Type != "step_start" {
		t.Fatalf("events = %+v", result.SessionEvents)
	}
	resumed, err := session.Resume(context.Background(), "pre-commit failed; fix it")
	if err != nil {
		t.Fatal(err)
	}
	if resumed.SessionID != "ses_fixture" || resumed.SessionState != SessionCompleted || len(resumed.SessionEvents) != 4 {
		t.Fatalf("resume result = %+v", resumed)
	}
	id, state, events := session.Snapshot()
	if id != "ses_fixture" || state != SessionCompleted || len(events) != 4 {
		t.Fatalf("snapshot = %q %q %d", id, state, len(events))
	}
	logged, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(logged)
	if strings.Count(text, "initial prompt") != 1 || strings.Count(text, "pre-commit failed; fix it") != 1 || strings.Count(text, "--session") != 1 {
		t.Fatalf("session runs/log mismatch: %s", text)
	}
	if err := session.Terminate(); err != nil {
		t.Fatal(err)
	}
}

func TestSessionCancelAndTerminate(t *testing.T) {
	bin := t.TempDir()
	marker := filepath.Join(t.TempDir(), "started")
	script := `#!/bin/sh
case "$*" in
  *"--version"*) echo 'opencode v2.4.1'; exit 0 ;;
  *"--help"*) echo '--format --standalone --model --agent'; exit 0 ;;
esac
touch "` + marker + `"
sleep 60
`
	writeExecutable(t, filepath.Join(bin, "nix"), script)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	adapter, err := New(t.TempDir(), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	session := &Session{adapter: adapter, Baseline: strings.Repeat("a", 40), Model: "local/coder", State: SessionRunning}
	done := make(chan struct{})
	var result Result
	var runErr error
	go func() {
		result, runErr = session.Resume(context.Background(), "start")
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("session did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := session.Cancel(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled session did not return")
	}
	if runErr == nil || !result.Cancelled || result.SessionState != SessionCancelled {
		t.Fatalf("cancel result = %+v err=%v", result, runErr)
	}
	_, state, _ := session.Snapshot()
	if state != SessionCancelled {
		t.Fatalf("state = %q", state)
	}
	idle := &Session{adapter: adapter, State: SessionRunning}
	if err := idle.Terminate(); err != nil {
		t.Fatal(err)
	}
	_, state, _ = idle.Snapshot()
	if state != SessionTerminated {
		t.Fatalf("terminated state = %q", state)
	}
}

func TestParseSessionEvents(t *testing.T) {
	output := strings.Join([]string{
		`{"type":"step_start","sessionID":"ses_1"}`,
		`{"type":"error","error":{"type":"provider.no-route","message":"no route"}}`,
		"not json",
		`{"foo":"bar"}`,
	}, "\n")
	events := parseSessionEvents(output)
	want := []SessionEvent{
		{Type: "step_start", SessionID: "ses_1"},
		{Type: "error", Message: "no route"},
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events = %+v, want %+v", events, want)
	}
	if eventSessionID(map[string]any{"properties": map[string]any{"sessionID": "ses_nested"}}) != "ses_nested" {
		t.Fatal("nested session id not parsed")
	}
	if eventErrorMessage(map[string]any{"error": map[string]any{"type": "kind"}}) != "kind" {
		t.Fatal("error type fallback missing")
	}
}

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0700); err != nil {
		t.Fatal(err)
	}
}
