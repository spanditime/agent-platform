package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spanditime/agent-platform/internal/config"
)

func TestAPIHealthAndAuthorization(t *testing.T) {
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/healthz", http.StatusOK},
		{"/readyz", http.StatusServiceUnavailable},
		{"/v1/projects", http.StatusUnauthorized},
		{"/v1/unknown", http.StatusNotImplemented},
		{"/console", http.StatusOK},
		{"/assets/console.js", http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		response := httptest.NewRecorder()
		newAPI(nil, config.ControlPlane{AdminToken: "admin"}).ServeHTTP(response, req)
		if response.Code != tc.want {
			t.Errorf("GET %s: status = %d, want %d", tc.path, response.Code, tc.want)
		}
	}
}

func TestLegacyAdminTokenIsOptionalTransitionPath(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/admin/session", nil)
	req.Header.Set("Authorization", "Bearer legacy-admin")
	response := httptest.NewRecorder()
	newAPI(nil, config.ControlPlane{AdminToken: "legacy-admin"}).ServeHTTP(response, req)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"authMode":"legacy"`) {
		t.Fatalf("legacy bearer status %d: %s", response.Code, response.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/v1/admin/session", nil)
	req.Header.Set("Authorization", "Bearer anything")
	response = httptest.NewRecorder()
	newAPI(nil, config.ControlPlane{}).ServeHTTP(response, req)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("bearer without configured legacy token status %d", response.Code)
	}
}
