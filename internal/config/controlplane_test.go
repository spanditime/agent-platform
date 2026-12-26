package config

import "testing"

func TestControlPlaneValidate(t *testing.T) {
	cases := []struct {
		name string
		cfg  ControlPlane
		ok   bool
	}{
		{"valid", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", AdminToken: "admin", IntegrationToken: "integration"}, true},
		{"missing database", ControlPlane{ListenAddr: "127.0.0.1:8080", AdminToken: "admin", IntegrationToken: "integration"}, false},
		{"bad database", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "http://localhost/platform", AdminToken: "admin", IntegrationToken: "integration"}, false},
		{"bad port", ControlPlane{ListenAddr: "127.0.0.1:0", DatabaseURL: "postgresql://localhost/platform", AdminToken: "admin", IntegrationToken: "integration"}, false},
		{"missing port", ControlPlane{ListenAddr: "localhost", DatabaseURL: "postgresql://localhost/platform", AdminToken: "admin", IntegrationToken: "integration"}, false},
		{"duplicate tokens", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", AdminToken: "admin", IntegrationToken: "admin"}, false},
		{"no n8n integration token", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", AdminToken: "admin"}, true},
		{"admin token optional for sessions", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform"}, true},
		{"password requires admin user", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", AdminPassword: "admin-password"}, false},
		{"admin credentials valid", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", AdminUser: "admin", AdminPassword: "admin-password"}, true},
		{"duplicate credential purposes", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", AdminToken: "same-secret", BootstrapSecret: "same-secret"}, false},
		{"relative bootstrap secret file", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", BootstrapSecretFile: "relative.secret"}, false},
		{"local secret backend", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "local"}, true},
		{"unsupported secret backend", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "memory"}, false},
		{"vault backend missing config", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "vault"}, false},
		{"vault backend loopback fixture", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "vault", VaultAddr: "http://127.0.0.1:8200", VaultToken: "vault-token"}, true},
		{"vault backend remote plaintext", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", SecretBackend: "vault", VaultAddr: "http://vault.example.invalid:8200", VaultToken: "vault-token"}, false},
		{"n8n webhook https", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", N8NWebhookURL: "https://n8n.example.invalid/webhook"}, true},
		{"n8n webhook loopback http", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", N8NWebhookURL: "http://127.0.0.1:5678/webhook"}, true},
		{"n8n webhook remote http rejected", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", N8NWebhookURL: "http://n8n.example.invalid/webhook"}, false},
		{"n8n webhook userinfo rejected", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", N8NWebhookURL: "https://user:pass@n8n.example.invalid/webhook"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(); (err == nil) != tc.ok {
				t.Fatalf("Validate() error = %v, want valid = %v", err, tc.ok)
			}
		})
	}
}
