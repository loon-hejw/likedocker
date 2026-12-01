package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNativeWorkspacePaths(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"": root, "/workspace": root, "/workspace/sub": sub} {
		got, err := nativeWorkingDir(root, path)
		if err != nil || got != want {
			t.Errorf("%q: %s, %v", path, got, err)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/workspace/missing", "/workspace/alias", "/tmp", "/workspace/../dir"} {
		if _, err := nativeWorkingDir(root, path); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
}
