package pipeline

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// copyTree recursively copies the directory tree at src into dst, creating dst
// and intermediate directories. Regular files are copied with their permission
// bits preserved. Symlinks are dereferenced and copied as regular files; other
// non-regular entries (devices, sockets) are skipped. src must be a directory.
func copyTree(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("stat context %s: %w", src, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("context %s is not a directory", src)
	}
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !d.Type().IsRegular() {
			// Not a regular file — may be a symlink; dereference it.
			resolved, serr := os.Stat(path)
			if serr != nil {
				if os.IsNotExist(serr) {
					// Dangling symlink — skip silently.
					return nil
				}
				return serr
			}
			if !resolved.Mode().IsRegular() {
				// Symlink to dir/socket/device — skip.
				return nil
			}
			return copyFile(path, target, resolved.Mode().Perm())
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		return copyFile(path, target, fi.Mode().Perm())
	})
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
