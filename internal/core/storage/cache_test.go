package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestOversizedPinnedKeyWaitsForItsHolder(t *testing.T) {
	b := CacheBudget{Root: t.TempDir(), Tenant: 100 << 10, Node: 100 << 10, EntryLimit: 4096}
	keys := []string{"owner-key"}
	h, err := b.Reserve("owner", keys, 4096)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(b.Root, keys[0])
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i := range 28 {
		if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = b.Reserve("owner", keys, 4096); !errors.Is(err, ErrCacheBusy) {
		t.Fatalf("pinned key: %v", err)
	}
	if err = h.Close(); err != nil {
		t.Fatal(err)
	}
	h, err = b.Reserve("owner", keys, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oversized key was not reclaimed: %v", err)
	}
}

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
