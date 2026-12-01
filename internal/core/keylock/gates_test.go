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

func TestSharedAccessAndExclusiveTrim(t *testing.T) {
	var gates Gates
	first, ok := gates.Shared(t.Context(), "scope", false)
	if !ok {
		t.Fatal("first reader could not enter")
	}
	second, ok := gates.Shared(t.Context(), "scope", false)
	if !ok {
		t.Fatal("readers did not overlap")
	}
	first()
	if _, ok := gates.Enter(t.Context(), "scope", false); ok {
		t.Fatal("writer entered with an active reader")
	}
	second()
	writer, ok := gates.Enter(t.Context(), "scope", false)
	if !ok {
		t.Fatal("writer did not obtain empty scope")
	}
	if _, ok := gates.Shared(t.Context(), "scope", false); ok {
		t.Fatal("reader entered during trim")
	}
	writer()
	if len(gates.entries) != 0 {
		t.Fatal("idle scope retained")
	}
}
