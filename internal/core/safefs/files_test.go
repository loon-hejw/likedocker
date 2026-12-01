package safefs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMetadataAndWorkspaceModes(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, name := range []string{"tool", "task.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteFile(root, "tool", []byte("content")); err != nil {
		t.Fatal(err)
	}
	if err := WriteJSON(dir, "task.json", map[string]string{"state": "running"}); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{"tool": 0700, "task.json": 0600} {
		info, err := root.Stat(name)
		if err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v %v", name, info, err)
		}
	}
}

func TestWriteConfigReplacesImageLink(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = root.WriteFile("original", []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = root.Symlink("original", "resolv.conf"); err != nil {
		t.Fatal(err)
	}
	if err = WriteFile(root, "resolv.conf", []byte("ordinary")); err == nil {
		t.Fatal("ordinary writes must reject links")
	}
	if err = WriteConfig(root, "resolv.conf", []byte("new")); err != nil {
		t.Fatal(err)
	}
	old, err := root.ReadFile("original")
	if err != nil || string(old) != "original" {
		t.Fatal(string(old), err)
	}
	st, err := root.Lstat("resolv.conf")
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0644 {
		t.Fatal(st, err)
	}
}
