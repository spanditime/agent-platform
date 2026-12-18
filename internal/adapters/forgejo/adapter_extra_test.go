package forgejo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewAndRepositoryURLValidation(t *testing.T) {
	for _, base := range []string{"", "not-a-url", "ftp://example.invalid", "https://user:pass@example.invalid", "https://example.invalid?x=1"} {
		if _, err := New(base, "token fixture"); err == nil {
			t.Fatalf("invalid Forgejo URL %q accepted", base)
		}
	}
	for _, auth := range []string{"", "Bearer token", "token"} {
		if _, err := New("https://example.invalid", auth); err == nil {
			t.Fatalf("invalid authorization %q accepted", auth)
		}
	}
	if _, err := New("https://example.invalid", "Basic fixture"); err != nil {
		t.Fatalf("valid Basic auth rejected: %v", err)
	}
	for raw, want := range map[string]string{
		"https://forgejo.example.invalid/owner/repo":     "owner/repo",
		"https://forgejo.example.invalid/owner/repo.git": "owner/repo",
		"https://forgejo.example.invalid/owner/re po/":   "owner/re%20po",
	} {
		got, err := RepositoryFromURL(raw)
		if err != nil || got != want {
			t.Fatalf("RepositoryFromURL(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"https://example.invalid/owner", "https://example.invalid/owner/repo/extra"} {
		if _, err := RepositoryFromURL(raw); err == nil {
			t.Fatalf("invalid repository URL %q accepted", raw)
		}
	}
}

func TestAdapterPaginationErrorsAndNonDirectoryContent(t *testing.T) {
	ctx := context.Background()
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case r.URL.Path == "/api/v1/repos/fixture/repo/pulls":
			page := r.URL.Query().Get("page")
			if page == "1" {
				pulls := make([]map[string]any, 50)
				for i := range pulls {
					pulls[i] = map[string]any{"number": i + 1, "head": map[string]string{"ref": "other", "sha": "other"}}
				}
				_ = writeJSONFixture(w, pulls)
				return
			}
			_ = writeJSONFixture(w, []map[string]any{{"number": 99, "head": map[string]string{"ref": "feature", "sha": "abc"}}, {"number": 100, "head": map[string]string{"ref": "feature", "sha": "abc"}}})
		case strings.HasPrefix(r.URL.Path, "/api/v1/repos/fixture/repo/contents/file.md"):
			_ = writeJSONFixture(w, map[string]string{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte("x"))})
		case strings.HasPrefix(r.URL.Path, "/api/v1/repos/fixture/repo/contents/dir"):
			_ = writeJSONFixture(w, []map[string]string{{"type": "dir", "name": "dir"}})
		case strings.HasPrefix(r.URL.Path, "/api/v1/repos/fixture/repo/contents/badbase64"):
			_ = writeJSONFixture(w, map[string]string{"type": "file", "encoding": "base64", "content": "!!!"})
		case strings.HasPrefix(r.URL.Path, "/api/v1/repos/fixture/repo/contents/dirmeta"):
			_ = writeJSONFixture(w, map[string]string{"type": "dir", "name": "dirmeta"})
		case strings.HasPrefix(r.URL.Path, "/api/v1/repos/fixture/repo/contents/error"):
			http.Error(w, "server failure", http.StatusInternalServerError)
		case strings.HasPrefix(r.URL.Path, "/api/v1/repos/fixture/repo/contents/emptyfile"):
			_ = writeJSONFixture(w, map[string]string{"type": "file", "name": "emptyfile"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter, err := New(server.URL, "token fixture")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := adapter.FindByHead(ctx, "fixture/repo", "feature", "abc"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous PR lookup error = %v", err)
	}
	if _, err := adapter.Contents(ctx, "fixture/repo", "file.md", "abc"); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("file contents error = %v", err)
	}
	if _, found, err := adapter.FileContent(ctx, "fixture/repo", "dir", "abc"); err == nil || found || !strings.Contains(err.Error(), "not a file") {
		t.Fatalf("directory file content result found=%v err=%v", found, err)
	}
	if _, _, err := adapter.FileContent(ctx, "fixture/repo", "badbase64", "abc"); err == nil {
		t.Fatal("invalid base64 accepted")
	}
	if _, _, err := adapter.FileContent(ctx, "fixture/repo", "dirmeta", "abc"); err == nil || !strings.Contains(err.Error(), "not a file") {
		t.Fatalf("non-file type error = %v", err)
	}
	if _, _, err := adapter.FileContent(ctx, "fixture/repo", "error", "abc"); err == nil {
		t.Fatal("upstream server error returned nil")
	}
	if content, found, err := adapter.FileContent(ctx, "fixture/repo", "emptyfile", "abc"); err != nil || !found || content != "" {
		t.Fatalf("empty file content=%q found=%v err=%v", content, found, err)
	}
	if _, _, err := adapter.FileContent(ctx, "fixture/repo", "missing", "abc"); err != nil {
		t.Fatalf("not found should be found=false, got %v", err)
	}
	var httpErr *HTTPError
	if err := adapter.request(ctx, http.MethodGet, "fixture/repo/missing", nil, nil); err == nil || !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusNotFound {
		t.Fatalf("HTTPError = %+v err=%v", httpErr, err)
	}
	if len(paths) == 0 {
		t.Fatal("no requests recorded")
	}
}

func TestFindByHeadRejectsPageLimitOverflow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pulls := make([]map[string]any, 50)
		for i := range pulls {
			pulls[i] = map[string]any{"number": i + 1, "head": map[string]string{"ref": "other", "sha": "other"}}
		}
		_ = writeJSONFixture(w, pulls)
	}))
	defer server.Close()
	adapter, err := New(server.URL, "token fixture")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := adapter.FindByHead(context.Background(), "fixture/repo", "feature", "abc"); err == nil || !strings.Contains(err.Error(), "page limit") {
		t.Fatalf("page limit overflow error = %v", err)
	}
}

func writeJSONFixture(w http.ResponseWriter, value any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(value)
}
