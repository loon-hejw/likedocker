package local

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCustomRootWithOfflineBundle(t *testing.T) {
	root, bundle := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(bundle, "runtime"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "runtime", "sources.lock"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := (Options{StateRoot: root, Bundle: bundle}).Sessions(root)
	if err != nil {
		t.Fatal(err)
	}
	if path := m.TaskFile("demo"); path != filepath.Join(root, "sessions", "demo", "task.json") {
		t.Fatal(path)
	}
	if _, err := (Options{StateRoot: "relative"}).Root(); err == nil {
		t.Fatal("accepted relative root")
	}
}
