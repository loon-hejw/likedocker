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
