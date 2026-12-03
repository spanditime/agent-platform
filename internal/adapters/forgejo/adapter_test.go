package forgejo

import (
	"context"
	"os"
	"testing"
	"time"
)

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
