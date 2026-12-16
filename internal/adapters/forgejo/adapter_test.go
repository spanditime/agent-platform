package forgejo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestQueueSourceAndMergeMethods(t *testing.T) {
	var mergedBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/repos/fixture/repo/branches/main":
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "main", "commit": map[string]string{"id": strings.Repeat("a", 40)}})
		case "/api/v1/repos/fixture/repo/contents/openspec/changes":
			if r.URL.Query().Get("ref") != strings.Repeat("a", 40) {
				http.Error(w, "missing ref", 400)
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]string{{"type": "dir", "name": "01-change", "path": "openspec/changes/01-change"}})
		case "/api/v1/repos/fixture/repo/contents/openspec/changes/01-change/proposal.md":
			_ = json.NewEncoder(w).Encode(map[string]string{"type": "file", "name": "proposal.md", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte("# Proposal\n")) + "\n"})
		case "/api/v1/repos/fixture/repo/contents/missing.md":
			http.NotFound(w, r)
		case "/api/v1/repos/fixture/repo/pulls/3/merge":
			if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Authorization"), "token ") {
				http.Error(w, "unauthorized", 401)
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&mergedBody)
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter, err := New(server.URL, "token fixture")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ref := strings.Repeat("a", 40)
	branch, err := adapter.Branch(ctx, "fixture/repo", "main")
	if err != nil || branch.Commit.ID != ref {
		t.Fatalf("branch = %+v err=%v", branch, err)
	}
	entries, err := adapter.Contents(ctx, "fixture/repo", "openspec/changes", ref)
	if err != nil || len(entries) != 1 || entries[0].Name != "01-change" || entries[0].Type != "dir" {
		t.Fatalf("contents = %+v err=%v", entries, err)
	}
	content, found, err := adapter.FileContent(ctx, "fixture/repo", "openspec/changes/01-change/proposal.md", ref)
	if err != nil || !found || content != "# Proposal\n" {
		t.Fatalf("file content = %q found=%v err=%v", content, found, err)
	}
	if _, found, err := adapter.FileContent(ctx, "fixture/repo", "missing.md", ref); err != nil || found {
		t.Fatalf("missing file found=%v err=%v", found, err)
	}
	if err := adapter.MergePull(ctx, "fixture/repo", 3, ref, "merge message"); err != nil {
		t.Fatal(err)
	}
	if mergedBody["Do"] != "merge" || mergedBody["head_commit_id"] != ref || mergedBody["MergeMessageField"] != "merge message" {
		t.Fatalf("merge body = %v", mergedBody)
	}
}

func TestPinnedForgejoFixture(t *testing.T) {
	base := os.Getenv("AP_TEST_FORGEJO_URL")
	if base == "" {
		t.Skip("AP_TEST_FORGEJO_URL not set")
	}
	a, err := New(base, os.Getenv("AP_TEST_FORGEJO_AUTHORIZATION"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	protection, err := a.Protection(ctx, "fixture/fixture", "main")
	if err != nil || !protection.ApplyToAdmins || !protection.EnableStatusCheck || protection.RequiredApprovals != 1 {
		t.Fatalf("protection %+v err=%v", protection, err)
	}
	pull, err := a.Pull(ctx, "fixture/fixture", 2)
	if err != nil || pull.Head.SHA != os.Getenv("AP_TEST_FORGEJO_HEAD") {
		t.Fatalf("pull %+v err=%v", pull, err)
	}
	reviews, err := a.Reviews(ctx, "fixture/fixture", 2)
	if err != nil || len(reviews) == 0 || reviews[0].CommitID != pull.Head.SHA {
		t.Fatalf("reviews %+v err=%v", reviews, err)
	}
	statuses, err := a.Statuses(ctx, "fixture/fixture", pull.Head.SHA)
	if err != nil || len(statuses) == 0 || statuses[0].State != "success" || statuses[0].Creator.Login != "fixture" {
		t.Fatalf("statuses %+v err=%v", statuses, err)
	}
	found, ok, err := a.FindByHead(ctx, "fixture/fixture", "feature2", pull.Head.SHA)
	if err != nil || !ok || found.Number != 2 {
		t.Fatalf("find PR %+v ok=%v err=%v", found, ok, err)
	}
	created, err := a.CreateDraft(ctx, "fixture/fixture", "main", "feature4", "Adapter fixture")
	if err != nil || !created.Draft || created.Head.SHA != os.Getenv("AP_TEST_FORGEJO_NEW_HEAD") {
		t.Fatalf("created draft %+v err=%v", created, err)
	}
}
