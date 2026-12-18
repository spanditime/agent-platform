package opencode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNewValidatesWorkspaceAndIsolatedHome(t *testing.T) {
	workspace := t.TempDir()
	home := filepath.Join(t.TempDir(), "home")
	adapter, err := New(workspace, home, nil)
	if err != nil || adapter == nil {
		t.Fatalf("valid adapter rejected: %v", err)
	}
	info, err := os.Stat(home)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("home mode/stat: %v %v", info, err)
	}
	if _, err := New("/", home, nil); err == nil {
		t.Fatal("workspace root accepted")
	}
	if _, err := New(workspace, "", nil); err == nil {
		t.Fatal("empty home accepted")
	}
	if _, err := New(workspace, workspace, nil); err == nil {
		t.Fatal("home equal to workspace accepted")
	}
	if _, err := New(workspace, filepath.Join(workspace, "home"), nil); err == nil {
		t.Fatal("home inside workspace accepted")
	}
}

func TestExecuteClaimRejectsIncompleteOrRemoteClaims(t *testing.T) {
	adapter := &Adapter{Home: t.TempDir()}
	token := strings.Repeat("a", 64)
	for name, args := range map[string][6]string{
		"missing provider": {"base", "", "model", "http://127.0.0.1:8080/v1/inference/x", token, "prompt"},
		"missing model":    {"base", "provider", "", "http://127.0.0.1:8080/v1/inference/x", token, "prompt"},
		"short token":      {"base", "provider", "model", "http://127.0.0.1:8080/v1/inference/x", "short", "prompt"},
		"remote url":       {"base", "provider", "model", "https://example.invalid/v1/inference/x", token, "prompt"},
		"non-loopback":     {"base", "provider", "model", "http://10.0.0.5:8080/v1/inference/x", token, "prompt"},
	} {
		if _, err := adapter.ExecuteClaim(context.Background(), args[0], args[1], args[2], args[3], args[4], args[5]); err == nil {
			t.Fatalf("%s claim accepted", name)
		}
	}
}

func TestConfigureClaimReasoningEffort(t *testing.T) {
	token := strings.Repeat("a", 64)
	url := "http://127.0.0.1:8080/v1/inference/x"
	readModelBody := func(t *testing.T, adapter *Adapter, providerID, model string) map[string]string {
		t.Helper()
		if _, cleanup, err := adapter.ConfigureClaim(providerID, model, url, token); err != nil {
			t.Fatalf("ConfigureClaim: %v", err)
		} else {
			defer cleanup()
		}
		data, err := os.ReadFile(filepath.Join(adapter.Home, "config", "opencode", "opencode.json"))
		if err != nil {
			t.Fatal(err)
		}
		var config struct {
			Providers map[string]struct {
				Models map[string]struct {
					Body map[string]string `json:"body"`
				} `json:"models"`
			} `json:"providers"`
		}
		if err := json.Unmarshal(data, &config); err != nil {
			t.Fatal(err)
		}
		for _, provider := range config.Providers {
			return provider.Models[model].Body
		}
		t.Fatal("no provider in generated config")
		return nil
	}

	adapter := &Adapter{Home: t.TempDir(), ReasoningEffort: "low"}
	if body := readModelBody(t, adapter, "deepseek", "deepseek-flash"); body["reasoning_effort"] != "low" {
		t.Fatalf("reasoning_effort body = %v, want low", body)
	}
	adapter.ReasoningEffort = ""
	if body := readModelBody(t, adapter, "deepseek", "deepseek-flash"); len(body) != 0 {
		t.Fatalf("unexpected body without reasoning effort: %v", body)
	}
	adapter.ReasoningEffort = "low"
	if body := readModelBody(t, adapter, "chatgpt", "gpt-test"); len(body) != 0 {
		t.Fatalf("chatgpt claim received reasoning_effort body: %v", body)
	}
}

func TestParsePorcelainZAndCommandValidation(t *testing.T) {
	got := parsePorcelainZ([]byte(" M cmd/main.go\x00R  new.txt\x00old.txt\x00?? extra.txt\x00"))
	want := []string{"cmd/main.go", "new.txt", "old.txt", "extra.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsePorcelainZ = %v, want %v", got, want)
	}
	if got := parsePorcelainZ(nil); len(got) != 0 {
		t.Fatalf("empty porcelain = %v", got)
	}
	adapter := &Adapter{Workspace: t.TempDir(), Home: t.TempDir(), AuthEnv: map[string]string{"BAD=KEY": "value"}}
	if _, _, _, err := adapter.command(context.Background(), "opencode", "--version"); err == nil {
		t.Fatal("invalid agent environment key accepted")
	}
	adapter.AuthEnv = map[string]string{"HOME": "/tmp/override"}
	if _, _, _, err := adapter.command(context.Background(), "opencode", "--version"); err == nil {
		t.Fatal("protected agent environment key accepted")
	}
	adapter.AuthEnv = map[string]string{"XDG_CONFIG_HOME": "/tmp/override"}
	if _, _, _, err := adapter.command(context.Background(), "opencode", "--version"); err == nil {
		t.Fatal("XDG override accepted")
	}
	adapter.AuthEnv = nil
	if _, _, _, err := adapter.command(context.Background()); err == nil {
		t.Fatal("empty command accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, err := adapter.command(ctx, "opencode", "--version"); err == nil {
		t.Fatal("cancelled command accepted")
	}
}
