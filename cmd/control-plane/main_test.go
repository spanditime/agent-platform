package main

import (
	"net/http"
	"net/http/httptest"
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
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		response := httptest.NewRecorder()
		newAPI(nil,config.ControlPlane{AdminToken:"admin"}).ServeHTTP(response, req)
		if response.Code != tc.want {
			t.Errorf("GET %s: status = %d, want %d", tc.path, response.Code, tc.want)
		}
	}
}
