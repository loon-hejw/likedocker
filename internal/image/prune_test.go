package image

import (
	"os"
	"path/filepath"
	"testing"
)

// writeLayer creates layers/sha256/<hex>/file with the given bytes.
func writeLayer(t *testing.T, s *Store, hex string, data []byte) {
	t.Helper()
	dir := s.LayerPath(hex)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), data, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestPruneLayers(t *testing.T) {
	s := NewStore(t.TempDir())

	// shared layer used by both images; each image has one unique layer.
	writeLayer(t, s, "shared", []byte("shared-data"))
	writeLayer(t, s, "uniqA", []byte("a"))
	writeLayer(t, s, "uniqB", []byte("bb"))
	// orphan layer not referenced by any manifest.
	writeLayer(t, s, "orphan", []byte("orphan-bytes"))

	if err := s.WriteImageManifest(ImageManifest{
		Name: "a", Tag: "latest", Layers: []string{"sha256:shared", "sha256:uniqA"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteImageManifest(ImageManifest{
		Name: "b", Tag: "latest", Layers: []string{"sha256:shared", "sha256:uniqB"},
	}); err != nil {
		t.Fatal(err)
	}

	// Remove image b; its manifest is gone but layers remain on disk.
	if err := s.RemoveImage("b", "latest"); err != nil {
		t.Fatal(err)
	}

	removed, freed, err := s.PruneLayers()
	if err != nil {
		t.Fatalf("PruneLayers: %v", err)
	}

	gotRemoved := map[string]bool{}
	for _, r := range removed {
		gotRemoved[r] = true
	}
	if !gotRemoved["uniqB"] || !gotRemoved["orphan"] {
		t.Errorf("removed = %v, want uniqB and orphan", removed)
	}
	if gotRemoved["shared"] || gotRemoved["uniqA"] {
		t.Errorf("removed referenced layers: %v", removed)
	}
	if freed <= 0 {
		t.Errorf("freed = %d, want > 0", freed)
	}
	if _, err := os.Stat(s.LayerPath("shared")); err != nil {
		t.Errorf("shared layer should be kept: %v", err)
	}
	if _, err := os.Stat(s.LayerPath("uniqB")); !os.IsNotExist(err) {
		t.Errorf("uniqB layer should be gone, stat err = %v", err)
	}
}

func TestPruneLayersNoLayersDir(t *testing.T) {
	s := NewStore(t.TempDir())
	removed, freed, err := s.PruneLayers()
	if err != nil {
		t.Fatalf("PruneLayers on empty store: %v", err)
	}
	if len(removed) != 0 || freed != 0 {
		t.Errorf("expected empty result, got removed=%v freed=%d", removed, freed)
	}
}

func TestPruneWaitsForManifest(t *testing.T) {
	s := NewStore(t.TempDir())
	lock, err := s.LockLayers(true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	writeLayer(t, s, "pending", nil)
	writeLayer(t, s, ".tmp-active", nil)
	done := make(chan error, 1)
	go func() { _, _, err := s.PruneLayers(); done <- err }()
	if err := s.WriteImageManifest(ImageManifest{Name: "demo", Tag: "latest", Layers: []string{"sha256:pending"}}); err != nil {
		t.Fatal(err)
	}
	if err = lock.Close(); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pending", ".tmp-active"} {
		if _, err := os.Stat(s.LayerPath(name)); err != nil {
			t.Fatal(err)
		}
	}
}
