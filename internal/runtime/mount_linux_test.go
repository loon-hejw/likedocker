package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenVolumeTargetKeepsPhysicalDirectory(t *testing.T) {
	root := t.TempDir()
	fd, err := openVolumeTarget(root, "/workspace/build")
	if err != nil {
		t.Fatal(err)
	}
	defer fd.Close()
	st, err := fd.Stat()
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.Stat(filepath.Join(root, "workspace/build"))
	if err != nil || !os.SameFile(st, target) {
		t.Fatal(target, err)
	}
	if err = os.Symlink("workspace", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/alias", "/alias/build", "workspace", "/"} {
		if f, err := openVolumeTarget(root, target); err == nil {
			f.Close()
			t.Errorf("unexpected destination %s", target)
		}
	}
}
