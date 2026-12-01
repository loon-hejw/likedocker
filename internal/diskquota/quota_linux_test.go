package diskquota

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestIndependentXFSProjects(t *testing.T) {
	mount := os.Getenv("LIKEDOCKER_TEST_XFS")
	if mount == "" {
		t.Skip("set LIKEDOCKER_TEST_XFS to a scratch XFS mount with project quotas")
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(mount, &fs); err != nil {
		t.Fatal(err)
	}
	if fs.Bavail*uint64(fs.Bsize) < 1200<<20 {
		t.Fatal("fixture needs at least 1200 MiB free to distinguish the quota from a full filesystem")
	}
	project := func() string {
		t.Helper()
		dir, err := os.MkdirTemp(mount, "likedocker-quota-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := Remove(dir, func() error { return os.RemoveAll(dir) }); err != nil {
				t.Error(err)
			}
		})
		if err = Assign(dir, 1); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	first, second := project(), project()
	f, err := os.Create(filepath.Join(first, "workspace-data"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	err = unix.Fallocate(int(f.Fd()), 0, 0, 1100<<20)
	if !errors.Is(err, unix.EDQUOT) && !errors.Is(err, unix.ENOSPC) {
		t.Fatalf("allocation beyond 1 GiB: %v", err)
	}
	if err = os.WriteFile(filepath.Join(second, "workspace-data"), []byte("independent"), 0600); err != nil {
		t.Fatal(err)
	}
}
