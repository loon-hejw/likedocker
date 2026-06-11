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
	return filepath.Walk(src, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if fi.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !fi.Mode().IsRegular() {
			// filepath.Walk does not follow symlinks; stat to dereference.
			resolved, serr := os.Stat(path)
			if serr != nil || !resolved.Mode().IsRegular() {
				return nil // skip symlink-to-dir/special and unreadable entries
			}
			fi = resolved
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
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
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
