package pipeline

import (
	"os"
	"path/filepath"
	"strings"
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
	err := copyTree(filepath.Join(t.TempDir(), "nope"), dst)
	if err == nil {
		t.Error("expected error for missing src")
	}
	if !strings.Contains(err.Error(), "nope") {
		t.Errorf("error %q should contain %q", err.Error(), "nope")
	}
}

func TestCopyTreeSymlink(t *testing.T) {
	src := t.TempDir()
	// src/a.txt (0644)
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("alpha"), 0644); err != nil {
		t.Fatal(err)
	}
	// src/link.txt -> a.txt (symlink)
	if err := os.Symlink("a.txt", filepath.Join(src, "link.txt")); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "out")
	if err := copyTree(src, dst); err != nil {
		t.Fatalf("copyTree: %v", err)
	}

	// link.txt should exist as a regular file (not a symlink) with content "alpha"
	info, err := os.Lstat(filepath.Join(dst, "link.txt"))
	if err != nil {
		t.Fatalf("lstat link.txt: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Error("link.txt in dst should not be a symlink")
	}
	if !info.Mode().IsRegular() {
		t.Errorf("link.txt in dst should be a regular file, got mode %v", info.Mode())
	}
	got, err := os.ReadFile(filepath.Join(dst, "link.txt"))
	if err != nil {
		t.Fatalf("read link.txt: %v", err)
	}
	if string(got) != "alpha" {
		t.Errorf("link.txt content = %q, want %q", string(got), "alpha")
	}
}

func TestCopyTreeBoundsContextLinks(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	outside := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(outside, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(src, dst); err == nil {
		t.Fatal("accepted an out-of-context file")
	}
	if _, err := os.Lstat(filepath.Join(dst, "alias")); !os.IsNotExist(err) {
		t.Fatalf("unexpected copied entry: %v", err)
	}
}
