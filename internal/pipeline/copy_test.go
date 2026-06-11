package pipeline

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyTree(t *testing.T) {
	src := t.TempDir()
	// src/a.txt (0644), src/sub/b.sh (0755)
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("alpha"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "b.sh"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "out")
	if err := copyTree(src, dst); err != nil {
		t.Fatalf("copyTree: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dst, "a.txt"))
	if err != nil || string(got) != "alpha" {
		t.Errorf("a.txt = %q, %v", got, err)
	}
	info, err := os.Stat(filepath.Join(dst, "sub", "b.sh"))
	if err != nil {
		t.Fatalf("stat b.sh: %v", err)
	}
	if info.Mode().Perm() != 0755 {
		t.Errorf("b.sh perm = %o, want 0755", info.Mode().Perm())
	}
	gotb, err := os.ReadFile(filepath.Join(dst, "sub", "b.sh"))
	if err != nil || string(gotb) != "#!/bin/sh\n" {
		t.Errorf("b.sh = %q, %v", gotb, err)
	}
}

func TestCopyTreeMissingSrc(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "out")
	if err := copyTree(filepath.Join(t.TempDir(), "nope"), dst); err == nil {
		t.Error("expected error for missing src")
	}
}
