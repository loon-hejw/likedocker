package volume

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveHostPath(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "lib"))
	// Source starting with "/" is a host bind mount, used as-is.
	m, err := s.Resolve("/host/data:/data")
	if err != nil {
		t.Fatalf("Resolve host: %v", err)
	}
	if m.Source != "/host/data" || m.Target != "/data" {
		t.Errorf("got %+v, want {/host/data /data}", m)
	}
}

func TestResolveNamedVolume(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "lib"))
	// A non-path source is a named volume; it is created and resolved to its dir.
	m, err := s.Resolve("myvol:/data")
	if err != nil {
		t.Fatalf("Resolve named: %v", err)
	}
	if m.Source != s.Path("myvol") {
		t.Errorf("named source = %q, want %q", m.Source, s.Path("myvol"))
	}
	if m.Target != "/data" {
		t.Errorf("target = %q, want /data", m.Target)
	}
	// Resolving a named volume creates its directory.
	if _, err := statDir(s.Path("myvol")); err != nil {
		t.Errorf("named volume dir not created: %v", err)
	}
}

func TestResolveInvalid(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "lib"))
	for _, spec := range []string{
		"",          // empty
		"/data",     // no colon
		"name:data", // target not absolute
		"name:",     // empty target
		":/data",    // empty source
	} {
		if _, err := s.Resolve(spec); err == nil {
			t.Errorf("Resolve(%q) expected error, got nil", spec)
		}
	}
}

func statDir(p string) (bool, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return false, err
	}
	return fi.IsDir(), nil
}
