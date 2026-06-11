package image

import "testing"

func TestStorePaths(t *testing.T) {
	s := NewStore("/var/lib/likedocker")

	if got := s.ImageDir("alpine", "latest"); got != "/var/lib/likedocker/images/alpine/latest" {
		t.Errorf("ImageDir = %q", got)
	}
	if got := s.LayerDir("alpine", "latest"); got != "/var/lib/likedocker/images/alpine/latest/layer" {
		t.Errorf("LayerDir = %q", got)
	}
	if got := s.ManifestPath("alpine", "latest"); got != "/var/lib/likedocker/images/alpine/latest/manifest.json" {
		t.Errorf("ManifestPath = %q", got)
	}
	if got := s.ImageManifestPath("alpine", "latest"); got != "/var/lib/likedocker/images/alpine/latest/manifest.json" {
		t.Errorf("ImageManifestPath = %q", got)
	}
	if got := s.LayerPath("sha256:abc123"); got != "/var/lib/likedocker/layers/sha256/abc123" {
		t.Errorf("LayerPath = %q", got)
	}
	if got := s.LayerPath("abc123"); got != "/var/lib/likedocker/layers/sha256/abc123" {
		t.Errorf("LayerPath bare hex = %q", got)
	}
	if got := s.ContainerDir("abc123"); got != "/var/lib/likedocker/containers/abc123" {
		t.Errorf("ContainerDir = %q", got)
	}
}

func TestDefaultStoreRoot(t *testing.T) {
	if s := DefaultStore(); s.Root != "/var/lib/likedocker" {
		t.Errorf("DefaultStore root = %q, want /var/lib/likedocker", s.Root)
	}
}

func TestParseImageRef(t *testing.T) {
	cases := []struct {
		ref, name, tag string
	}{
		{"alpine:latest", "alpine", "latest"},
		{"alpine", "alpine", "latest"},
		{"ubuntu:24.04", "ubuntu", "24.04"},
		{"alpine:", "alpine", "latest"},
	}
	for _, c := range cases {
		name, tag := ParseImageRef(c.ref)
		if name != c.name || tag != c.tag {
			t.Errorf("ParseImageRef(%q) = (%q,%q), want (%q,%q)", c.ref, name, tag, c.name, c.tag)
		}
	}
}
