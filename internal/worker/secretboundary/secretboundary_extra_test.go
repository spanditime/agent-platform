package secretboundary

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateFileAndProcessValidation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	for _, name := range []string{"", "Upper", "../escape", "has space"} {
		if _, err := WritePrivateFile(dir, name, "value"); err == nil {
			t.Fatalf("invalid secret file name %q accepted", name)
		}
	}
	if _, err := WritePrivateFile("relative", "name", "value"); err == nil {
		t.Fatal("relative private directory accepted")
	}
	permissive := t.TempDir()
	if err := os.Chmod(permissive, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := WritePrivateFile(permissive, "name", "value"); err == nil {
		t.Fatal("permissive private directory accepted")
	}
	path, err := WritePrivateFile(dir, "name", "value")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WritePrivateFile(dir, "name", "second"); err == nil {
		t.Fatal("existing secret file overwritten")
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("secret file = %v %v", info, err)
	}
	if _, _, _, err := RunProcess(context.Background(), t.TempDir(), nil, nil); err == nil {
		t.Fatal("empty process command accepted")
	}
	stdout, stderr, code, err := RunProcess(context.Background(), t.TempDir(), []string{"/bin/sh", "-c", "exit 3"}, map[string]string{"external-api": path})
	if err == nil || code != 3 || stdout != "" || stderr != "" {
		t.Fatalf("process exit code=%d err=%v", code, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, err := RunProcess(ctx, t.TempDir(), []string{"/bin/sh", "-c", "sleep 5"}, nil); err == nil {
		t.Fatal("cancelled process did not return error")
	}
	if got := Redact("aaabbb-secret", []string{"", "secret", "aaabbb-secret", "secret"}); strings.Contains(got, "secret") || strings.Contains(got, "aaabbb") {
		t.Fatalf("redaction = %q", got)
	}
	if _, err := RedactJSON(map[string]any{"bad": make(chan int)}, nil); err == nil {
		t.Fatal("unmarshalable JSON accepted")
	}
}
