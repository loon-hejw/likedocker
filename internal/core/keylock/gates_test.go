package keylock

import (
	"context"
	"testing"
)

func TestCancelledWaiterDoesNotRetainOrReleaseKey(t *testing.T) {
	var g Gates
	release, ok := g.Enter(t.Context(), "a", true)
	if !ok {
		t.Fatal("failed first enter")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, ok := g.Enter(ctx, "a", true); ok {
		t.Fatal("cancelled waiter entered")
	}
	if _, ok := g.Enter(t.Context(), "a", false); ok {
		t.Fatal("key released early")
	}
	b, ok := g.Enter(t.Context(), "b", false)
	if !ok {
		t.Fatal("unrelated key blocked")
	}
	b()
	release()
	if len(g.entries) != 0 {
		t.Fatal("unused gates retained")
	}
}
