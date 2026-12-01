package filetree

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Installed packages can leave read-only directories in a workspace.
func RemoveTree(dir string) error {
	if err := os.RemoveAll(dir); !errors.Is(err, fs.ErrPermission) {
		return err
	}
	err := filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		return os.Chmod(name, 0700)
	})
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}
