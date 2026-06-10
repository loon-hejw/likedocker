package image

import (
	"archive/tar"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// writeTestTar builds a small uncompressed tar at path with a dir, a file, and
// a symlink, mimicking a minimal rootfs.
func writeTestTar(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	tw := tar.NewWriter(f)
	defer tw.Close()

	// directory: bin/
	if err := tw.WriteHeader(&tar.Header{Name: "bin/", Typeflag: tar.TypeDir, Mode: 0755}); err != nil {
		t.Fatal(err)
	}
	// file: bin/hello
	content := []byte("hi\n")
	if err := tw.WriteHeader(&tar.Header{Name: "bin/hello", Typeflag: tar.TypeReg, Mode: 0644, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	// symlink: bin/link -> hello
	if err := tw.WriteHeader(&tar.Header{Name: "bin/link", Typeflag: tar.TypeSymlink, Linkname: "hello", Mode: 0777}); err != nil {
		t.Fatal(err)
	}
}

func TestImport(t *testing.T) {
	tmp := t.TempDir()
	tarPath := filepath.Join(tmp, "rootfs.tar")
	writeTestTar(t, tarPath)

	s := NewStore(filepath.Join(tmp, "store"))
	if err := s.Import(tarPath, "test", "v1"); err != nil {
		t.Fatalf("Import failed: %v", err)
	}

	// File extracted with correct content.
	got, err := os.ReadFile(filepath.Join(s.LayerDir("test", "v1"), "bin", "hello"))
	if err != nil {
		t.Fatalf("read extracted file: %v", err)
	}
	if string(got) != "hi\n" {
		t.Errorf("extracted content = %q, want %q", got, "hi\n")
	}

	// Symlink recreated.
	link := filepath.Join(s.LayerDir("test", "v1"), "bin", "link")
	if target, err := os.Readlink(link); err != nil || target != "hello" {
		t.Errorf("symlink target = %q (err %v), want %q", target, err, "hello")
	}

	// Manifest written and parseable.
	data, err := os.ReadFile(s.ManifestPath("test", "v1"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if m.Name != "test" || m.Tag != "v1" {
		t.Errorf("manifest = %+v, want name=test tag=v1", m)
	}
	if m.CreatedAt.IsZero() {
		t.Error("manifest CreatedAt is zero")
	}
}

func TestImportRejectsPathTraversal(t *testing.T) {
	tmp := t.TempDir()
	tarPath := filepath.Join(tmp, "evil.tar")
	f, err := os.Create(tarPath)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	// Malicious entry trying to escape the layer dir.
	_ = tw.WriteHeader(&tar.Header{Name: "../escape", Typeflag: tar.TypeReg, Mode: 0644, Size: 0})
	tw.Close()
	f.Close()

	s := NewStore(filepath.Join(tmp, "store"))
	if err := s.Import(tarPath, "evil", "v1"); err == nil {
		t.Error("expected Import to reject path traversal, got nil error")
	}
}
