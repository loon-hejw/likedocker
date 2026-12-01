package isolation

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMountPointRequiresPhysicalDirectory(t *testing.T) {
	root := t.TempDir()
	target, err := mountPoint(root, "/workspace/input", true)
	if err != nil || target != filepath.Join(root, "workspace/input") {
		t.Fatal(target, err)
	}
	if err = os.Symlink("workspace", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/alias", "/alias/input", "/", "relative"} {
		if _, err = mountPoint(root, p, true); err == nil {
			t.Errorf("unexpected mount destination %q", p)
		}
	}
}
