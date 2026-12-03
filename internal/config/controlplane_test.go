package config

import "testing"

func TestControlPlaneValidate(t *testing.T) {
	cases := []struct {
		name string
		cfg  ControlPlane
		ok   bool
	}{
		{"valid", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", AdminToken: "admin", WorkerToken: "worker", IntegrationToken: "integration"}, true},
		{"missing database", ControlPlane{ListenAddr: "127.0.0.1:8080", AdminToken: "admin", WorkerToken: "worker", IntegrationToken: "integration"}, false},
		{"bad database", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "http://localhost/platform", AdminToken: "admin", WorkerToken: "worker", IntegrationToken: "integration"}, false},
		{"bad port", ControlPlane{ListenAddr: "127.0.0.1:0", DatabaseURL: "postgresql://localhost/platform", AdminToken: "admin", WorkerToken: "worker", IntegrationToken: "integration"}, false},
		{"missing port", ControlPlane{ListenAddr: "localhost", DatabaseURL: "postgresql://localhost/platform", AdminToken: "admin", WorkerToken: "worker", IntegrationToken: "integration"}, false},
		{"duplicate tokens", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", AdminToken: "admin", WorkerToken: "admin", IntegrationToken: "integration"}, false},
		{"no n8n integration token", ControlPlane{ListenAddr: "127.0.0.1:8080", DatabaseURL: "postgresql://localhost/platform", AdminToken: "admin", WorkerToken: "worker"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(); (err == nil) != tc.ok {
				t.Fatalf("Validate() error = %v, want valid = %v", err, tc.ok)
			}
		})
	}
}
