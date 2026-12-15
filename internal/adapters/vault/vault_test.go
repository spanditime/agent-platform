package vault

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestKVv2AuthenticationAndVersionCheck(t *testing.T) {
	var mu sync.Mutex
	versions := map[string]int{}
	values := map[string]map[int]string{}
	returnWrong := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "vault-token" {
			http.Error(w, "denied", http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		key := strings.TrimSuffix(r.URL.Path, "?version=1")
		switch {
		case r.Method == http.MethodPost:
			var body map[string]map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				http.Error(w, "bad body", http.StatusBadRequest)
				return
			}
			versions[key]++
			version := versions[key]
			if values[key] == nil {
				values[key] = map[int]string{}
			}
			values[key][version] = body["data"]["value"]
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"version": version}})
		case r.Method == http.MethodGet:
			version := versions[key]
			if returnWrong {
				version++
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"data":     map[string]string{"value": values[key][versions[key]]},
				"metadata": map[string]any{"version": version, "destroyed": false},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := Client{Addr: server.URL, Token: "vault-token", Mount: "secret", Prefix: "agent-platform", HTTP: server.Client()}
	ctx := context.Background()
	version, err := client.Write(ctx, "fixture", "default", "external-api", "first-value")
	if err != nil || version != 1 {
		t.Fatalf("write version=%d err=%v", version, err)
	}
	version, err = client.Write(ctx, "fixture", "default", "external-api", "second-value")
	if err != nil || version != 2 {
		t.Fatalf("rotate version=%d err=%v", version, err)
	}
	value, err := client.Read(ctx, "fixture", "default", "external-api", 2)
	if err != nil || value != "second-value" {
		t.Fatalf("read value=%q err=%v", value, err)
	}
	returnWrong = true
	if _, err := client.Read(ctx, "fixture", "default", "external-api", 2); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("mismatched version accepted: %v", err)
	}
	bad := client
	bad.Token = "wrong-token"
	if _, err := bad.Read(ctx, "fixture", "default", "external-api", 2); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong auth not rejected: %v", err)
	}
	closed := server.URL
	server.Close()
	unavailable := Client{Addr: closed, Token: "vault-token", HTTP: &http.Client{}}
	if _, err := unavailable.Read(ctx, "fixture", "default", "external-api", 2); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unavailable backend not fail-closed: %v", err)
	}
}
