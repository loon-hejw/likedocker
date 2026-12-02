package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateStateRootUpgrade(t *testing.T) {
	for _, name := range []string{"services", "lost+found", "personal"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(root, 0755); err != nil {
				t.Fatal(err)
			}
			err := PrivateStateRoot(root)
			if (err == nil) != (name == "services") {
				t.Fatalf("upgrade %s: %v", name, err)
			}
			info, err := os.Stat(root)
			if err != nil {
				t.Fatal(err)
			}
			if (info.Mode().Perm() == 0700) != (name == "services") {
				t.Fatal(info.Mode())
			}
		})
	}
}
