package storage

import (
	"errors"
	"testing"
)

func TestDisjointCacheReservationsWaitForCapacity(t *testing.T) {
	b := CacheBudget{Root: t.TempDir(), Tenant: 300, Node: 1000}
	a, err := b.Reserve("owner", []string{"owner-a"}, 110)
	if err != nil {
		t.Fatal(err)
	}
	bb, err := b.Reserve("owner", []string{"owner-b"}, 110)
	if err != nil {
		t.Fatal(err)
	}
	defer bb.Close()
	if _, err = b.Reserve("owner", []string{"owner-c"}, 110); !errors.Is(err, ErrCacheBusy) {
		t.Fatalf("disjoint reservation: %v", err)
	}
	if _, err = b.Reserve("owner", []string{"owner-c"}, 301); !errors.Is(err, ErrCacheCapacity) {
		t.Fatalf("impossible reservation: %v", err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	c, err := b.Reserve("owner", []string{"owner-c"}, 110)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Close(); err != nil {
		t.Fatal(err)
	}
}
