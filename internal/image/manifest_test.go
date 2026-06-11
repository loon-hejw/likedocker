package image

import (
	"path/filepath"
	"testing"
	"time"
)

func TestImageManifestRoundTrip(t *testing.T) {
	s := NewStore(t.TempDir())
	m := ImageManifest{
		Name: "alpine", Tag: "latest", Registry: "docker.io",
		Platform: "linux/arm64",
		Layers:   []string{"sha256:aaa", "sha256:bbb"},
		PulledAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := s.WriteImageManifest(m); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := s.ReadImageManifest("alpine", "latest")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got.Registry != "docker.io" || len(got.Layers) != 2 || got.Layers[1] != "sha256:bbb" {
		t.Errorf("round-trip mismatch: %+v", got)
	}
}

func TestListAndRemoveImages(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir()))
	if err := s.WriteImageManifest(ImageManifest{Name: "a", Tag: "1", Layers: []string{"sha256:x"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteImageManifest(ImageManifest{Name: "b", Tag: "2", Layers: []string{"sha256:y"}}); err != nil {
		t.Fatal(err)
	}
	imgs, err := s.ListImages()
	if err != nil || len(imgs) != 2 {
		t.Fatalf("ListImages = %v (err %v), want 2", imgs, err)
	}
	if err := s.RemoveImage("a", "1"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	imgs, _ = s.ListImages()
	if len(imgs) != 1 {
		t.Errorf("after remove ListImages len = %d, want 1", len(imgs))
	}
	if err := s.RemoveImage("a", "1"); err == nil {
		t.Error("expected error removing missing image")
	}
}
