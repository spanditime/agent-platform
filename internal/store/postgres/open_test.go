package postgres

import (
	"context"
	"testing"
)

func TestOpenRejectsInvalidConfiguration(t *testing.T) {
	if pool, err := Open(context.Background(), "://invalid"); err == nil || pool != nil {
		t.Fatalf("invalid database URL accepted: pool=%v err=%v", pool, err)
	}
}
