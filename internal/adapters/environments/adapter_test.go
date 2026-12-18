package environments

import (
	"errors"
	"testing"
)

func TestAdapterFailsClosed(t *testing.T) {
	adapter, err := New()
	if adapter != nil || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("New() = %v, %v", adapter, err)
	}
}
