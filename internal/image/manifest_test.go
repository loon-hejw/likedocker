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

func TestImageManifestConfigRoundTrip(t *testing.T) {
	s := NewStore(t.TempDir())
	m := ImageManifest{
		Name: "golang", Tag: "alpine", Registry: "docker.io", Platform: "linux/arm64",
		Env:        []string{"PATH=/usr/local/go/bin:/usr/bin", "GOLANG_VERSION=1.22"},
		Entrypoint: []string{"/entrypoint.sh"},
		Cmd:        []string{"/bin/sh"},
		WorkingDir: "/go",
		Layers:     []string{"sha256:aaa"},
		PulledAt:   time.Now().UTC().Truncate(time.Second),
	}
	if err := s.WriteImageManifest(m); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := s.ReadImageManifest("golang", "alpine")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(got.Env) != 2 || got.Env[0] != "PATH=/usr/local/go/bin:/usr/bin" {
		t.Errorf("Env mismatch: %+v", got.Env)
	}
	if len(got.Entrypoint) != 1 || got.Entrypoint[0] != "/entrypoint.sh" {
		t.Errorf("Entrypoint mismatch: %+v", got.Entrypoint)
	}
	if len(got.Cmd) != 1 || got.Cmd[0] != "/bin/sh" {
		t.Errorf("Cmd mismatch: %+v", got.Cmd)
	}
	if got.WorkingDir != "/go" {
		t.Errorf("WorkingDir = %q", got.WorkingDir)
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
