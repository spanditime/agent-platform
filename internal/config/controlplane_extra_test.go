package config

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func baseValidConfig() ControlPlane {
	return ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform"}
}

func TestValidateRejectsUnsafeConfiguration(t *testing.T) {
	validKey := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	cases := []struct {
		name string
		cfg  ControlPlane
		want string
	}{
		{"listen address malformed", ControlPlane{ListenAddr: "not-an-address", DatabaseURL: "postgresql://localhost/platform"}, "AP_LISTEN_ADDR"},
		{"listen port too high", ControlPlane{ListenAddr: "127.0.0.1:65536", DatabaseURL: "postgresql://localhost/platform"}, "AP_LISTEN_ADDR"},
		{"listen port not numeric", ControlPlane{ListenAddr: "127.0.0.1:http", DatabaseURL: "postgresql://localhost/platform"}, "AP_LISTEN_ADDR"},
		{"database url missing scheme", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "localhost/platform"}, "AP_DATABASE_URL"},
		{"database url missing host", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgres:///platform"}, "AP_DATABASE_URL"},
		{"relative bootstrap file", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", BootstrapSecretFile: "secret"}, "AP_BOOTSTRAP_SECRET_FILE"},
		{"vault address userinfo", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "vault", VaultAddr: "https://user:pass@vault.example.invalid", VaultToken: "token"}, "AP_VAULT_ADDR"},
		{"vault address invalid scheme", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "vault", VaultAddr: "ftp://vault.example.invalid", VaultToken: "token"}, "AP_VAULT_ADDR"},
		{"vault address remote http", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "vault", VaultAddr: "http://vault.example.invalid", VaultToken: "token"}, "AP_VAULT_ADDR"},
		{"vault missing token", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "vault", VaultAddr: "https://vault.example.invalid"}, "AP_VAULT_TOKEN"},
		{"vault relative token file", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "vault", VaultAddr: "https://vault.example.invalid", VaultToken: "token", VaultTokenFile: "token.txt"}, "AP_VAULT_TOKEN_FILE"},
		{"duplicate admin and integration", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", AdminToken: "same", IntegrationToken: "same"}, "AP_INTEGRATION_TOKEN"},
		{"bad credential key base64", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", ChatGPTCredentialKey: "not-base64"}, "AP_CHATGPT_CREDENTIAL_KEY"},
		{"short credential key", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", ChatGPTCredentialKey: base64.StdEncoding.EncodeToString([]byte("short"))}, "AP_CHATGPT_CREDENTIAL_KEY"},
		{"relative key file", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", ChatGPTKeyFile: "key"}, "AP_CHATGPT_KEY_FILE"},
		{"inference url remote", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", ChatGPTInferenceURL: "http://example.invalid/v1/responses"}, "AP_CHATGPT_INFERENCE_URL"},
		{"inference url wrong path", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", ChatGPTInferenceURL: "http://127.0.0.1:1/v1/chat"}, "AP_CHATGPT_INFERENCE_URL"},
		{"valid https vault", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "vault", VaultAddr: "https://vault.example.invalid", VaultToken: "token", ChatGPTKeyFile: filepath.Join(t.TempDir(), "key"), ChatGPTCredentialKey: validKey}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("valid config rejected: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func clearControlPlaneEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"AP_LISTEN_ADDR", "AP_DATABASE_URL", "AP_ADMIN_TOKEN", "AP_ADMIN_USER", "AP_ADMIN_PASSWORD",
		"AP_BOOTSTRAP_SECRET", "AP_BOOTSTRAP_SECRET_FILE", "AP_INTEGRATION_TOKEN", "AP_FORGEJO_URL",
		"AP_FORGEJO_AUTHORIZATION", "AP_FORGEJO_AUTHORIZATION_FILE", "AP_FORGEJO_CI_ACTOR",
		"AP_FORGEJO_CI_CONTEXT", "AP_FORGEJO_WEBHOOK_SECRET", "AP_FORGEJO_COMMIT_NAME",
		"AP_FORGEJO_COMMIT_EMAIL", "AP_CHATGPT_CREDENTIAL_KEY", "AP_CHATGPT_KEY_FILE",
		"AP_CHATGPT_AUTHORIZE_URL", "AP_CHATGPT_TOKEN_URL", "AP_CHATGPT_JWKS_URL",
		"AP_CHATGPT_INFERENCE_URL", "AP_CHATGPT_DISCOVERY_URL", "AP_SECRET_BACKEND",
		"AP_VAULT_ADDR", "AP_VAULT_TOKEN", "AP_VAULT_TOKEN_FILE", "AP_VAULT_MOUNT",
		"AP_VAULT_PATH_PREFIX", "STATE_DIRECTORY",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadControlPlaneSecretFilesAndDefaults(t *testing.T) {
	clearControlPlaneEnv(t)
	t.Setenv("AP_DATABASE_URL", "postgresql://localhost/platform")
	state := t.TempDir()
	t.Setenv("STATE_DIRECTORY", state)
	t.Setenv("AP_VAULT_TOKEN_FILE", writePrivateFile(t, "vault-token\n", 0600))
	t.Setenv("AP_FORGEJO_AUTHORIZATION_FILE", writePrivateFile(t, "  token fixture  \n", 0600))
	t.Setenv("AP_BOOTSTRAP_SECRET_FILE", writePrivateFile(t, "bootstrap-secret\n", 0600))
	cfg, err := LoadControlPlane()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != "127.0.0.1:8080" || cfg.VaultToken != "vault-token" || cfg.ForgejoAuthorization != "token fixture" || cfg.BootstrapSecret != "bootstrap-secret" {
		t.Fatalf("unexpected loaded config: %+v", cfg)
	}
	if cfg.ChatGPTKeyFile != filepath.Join(state, "chatgpt-credential.key") {
		t.Fatalf("state directory key file = %q", cfg.ChatGPTKeyFile)
	}

	for name, mode := range map[string]os.FileMode{"world readable": 0644, "group readable": 0640} {
		t.Run(name, func(t *testing.T) {
			clearControlPlaneEnv(t)
			t.Setenv("AP_DATABASE_URL", "postgresql://localhost/platform")
			t.Setenv("AP_VAULT_TOKEN_FILE", writePrivateFile(t, "token\n", mode))
			if _, err := LoadControlPlane(); err == nil || !strings.Contains(err.Error(), "private regular file required") {
				t.Fatalf("permissive secret file error = %v", err)
			}
		})
	}
	t.Run("relative secret file", func(t *testing.T) {
		clearControlPlaneEnv(t)
		t.Setenv("AP_DATABASE_URL", "postgresql://localhost/platform")
		t.Setenv("AP_BOOTSTRAP_SECRET_FILE", "relative.secret")
		if _, err := LoadControlPlane(); err == nil || !strings.Contains(err.Error(), "private regular file required") {
			t.Fatalf("relative secret file error = %v", err)
		}
	})
	t.Run("symlink secret file", func(t *testing.T) {
		clearControlPlaneEnv(t)
		t.Setenv("AP_DATABASE_URL", "postgresql://localhost/platform")
		target := writePrivateFile(t, "token\n", 0600)
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		t.Setenv("AP_VAULT_TOKEN_FILE", link)
		if _, err := LoadControlPlane(); err == nil || !strings.Contains(err.Error(), "private regular file required") {
			t.Fatalf("symlink secret file error = %v", err)
		}
	})
	t.Run("directory secret file", func(t *testing.T) {
		clearControlPlaneEnv(t)
		t.Setenv("AP_DATABASE_URL", "postgresql://localhost/platform")
		t.Setenv("AP_VAULT_TOKEN_FILE", t.TempDir())
		if _, err := LoadControlPlane(); err == nil || !strings.Contains(err.Error(), "private regular file required") {
			t.Fatalf("directory secret file error = %v", err)
		}
	})
}

func writePrivateFile(t *testing.T, contents string, mode os.FileMode) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "secret")
	if err := os.WriteFile(path, []byte(contents), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}
