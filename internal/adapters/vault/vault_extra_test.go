package vault

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientValidationAndPathEscaping(t *testing.T) {
	if _, err := (Client{}).Read(context.Background(), "p", "e", "n", 1); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing addr/token error = %v", err)
	}
	for _, addr := range []string{"not-a-url", "ftp://vault.example.invalid", "http://user:pass@vault.example.invalid", "://bad"} {
		client := Client{Addr: addr, Token: "token", HTTP: &http.Client{}}
		if _, err := client.Read(context.Background(), "p", "e", "n", 1); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("address %q error = %v", addr, err)
		}
	}
	client := Client{}
	if got := client.Path("project one", "env/with space", "name?x"); !strings.Contains(got, "project%20one") || !strings.Contains(got, "env%2Fwith%20space") || !strings.Contains(got, "name%3Fx") {
		t.Fatalf("escaped path = %q", got)
	}
	if client.mount() != "secret" || client.prefix() != "agent-platform" {
		t.Fatalf("defaults mount=%q prefix=%q", client.mount(), client.prefix())
	}
	custom := Client{Mount: "kv", Prefix: "/team/platform/"}
	if got := custom.Path("p", "e", "n"); got != "/v1/kv/data/team%2Fplatform/p/e/n" {
		t.Fatalf("custom path = %q", got)
	}
}

func TestClientFailsClosedOnMalformedAndDestroyedResponses(t *testing.T) {
	ctx := context.Background()
	mode := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch mode {
		case "unauthorized":
			http.Error(w, "denied", http.StatusUnauthorized)
		case "forbidden":
			http.Error(w, "denied", http.StatusForbidden)
		case "server":
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		case "malformed":
			_, _ = w.Write([]byte("{not-json"))
		case "write-bad-version":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"version": 0}})
		case "write-fractional-version":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"version": 1.5}})
		case "destroyed":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"data": map[string]string{"value": "x"}, "metadata": map[string]any{"version": 1, "destroyed": true}}})
		case "missing-value":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"data": map[string]any{}, "metadata": map[string]any{"version": 1}}})
		}
	}))
	defer server.Close()
	client := Client{Addr: server.URL, Token: "token", HTTP: server.Client()}
	for _, tc := range []struct {
		mode string
		want error
	}{
		{"unauthorized", ErrUnauthorized},
		{"forbidden", ErrUnauthorized},
		{"server", ErrUnavailable},
		{"malformed", ErrUnavailable},
	} {
		mode = tc.mode
		if _, err := client.Read(ctx, "p", "e", "n", 1); !errors.Is(err, tc.want) {
			t.Fatalf("%s read error = %v, want %v", tc.mode, err, tc.want)
		}
	}
	for _, modeName := range []string{"write-bad-version", "write-fractional-version"} {
		mode = modeName
		if _, err := client.Write(ctx, "p", "e", "n", "value"); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s write error = %v", modeName, err)
		}
	}
	mode = "destroyed"
	if _, err := client.Read(ctx, "p", "e", "n", 1); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("destroyed version error = %v", err)
	}
	mode = "missing-value"
	if _, err := client.Read(ctx, "p", "e", "n", 1); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("missing value error = %v", err)
	}
	for _, bad := range []struct {
		path    string
		version int
	}{
		{"p", 1}, {"/v1/path", 0}, {"/v1/path", -1},
	} {
		if _, err := client.ReadPath(ctx, bad.path, bad.version); !errors.Is(err, ErrVersionMismatch) {
			t.Fatalf("ReadPath(%q,%d) error = %v", bad.path, bad.version, err)
		}
	}
}

func TestNumberParsing(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  int
		ok    bool
	}{
		{float64(2), 2, true},
		{float64(2.5), 0, false},
		{int(3), 3, true},
		{json.Number("4"), 4, true},
		{json.Number("bad"), 0, false},
		{"5", 0, false},
		{nil, 0, false},
	} {
		got, ok := number(tc.value)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("number(%v) = %d,%v; want %d,%v", tc.value, got, ok, tc.want, tc.ok)
		}
	}
}
