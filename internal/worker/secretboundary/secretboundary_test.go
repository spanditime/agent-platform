package secretboundary

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessOutputRedactionAndPrivateBoundary(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "boundary")
	path, err := WritePrivateFile(dir, "external-api", "super-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("secret file permissions: %v %v", info, err)
	}
	if info, err := os.Lstat(dir); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("secret directory permissions: %v %v", info, err)
	}
	script := `cat "$AP_SECRET_FILE_EXTERNAL_API"; printf 'err:' >&2; cat "$AP_SECRET_FILE_EXTERNAL_API" >&2`
	stdout, stderr, code, err := RunProcess(context.Background(), t.TempDir(), []string{"/bin/sh", "-c", script}, map[string]string{"external-api": path})
	if err != nil || code != 0 {
		t.Fatalf("process code=%d err=%v", code, err)
	}
	if strings.Contains(strings.Join([]string{stdout, stderr}, ""), "super-secret-value") == false {
		t.Fatal("test process did not actually print the secret")
	}
	if strings.Contains(Redact(stdout, []string{"super-secret-value"}), "super-secret-value") || strings.Contains(Redact(stderr, []string{"super-secret-value"}), "super-secret-value") {
		t.Fatal("redaction left secret value in process output")
	}
	if strings.Contains(strings.Join([]string{stdout, stderr}, ""), script) {
		t.Fatal("command echoed unexpectedly")
	}
	args := []string{"/bin/sh", "-c", script}
	for _, arg := range args {
		if strings.Contains(arg, "super-secret-value") {
			t.Fatal("secret value leaked into process arguments")
		}
	}
	raw, err := RedactJSON(map[string]any{"nested": map[string]any{"output": stdout, "quoted": "prefix-super-secret-value-suffix"}}, []string{"super-secret-value"})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "super-secret-value") || !strings.Contains(string(raw), "[REDACTED]") {
		t.Fatalf("result JSON redaction failed: %s", raw)
	}
}
