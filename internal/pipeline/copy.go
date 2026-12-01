package pipeline

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// copyTree recursively copies the directory tree at src into dst, creating dst
// and intermediate directories. Regular files are copied with their permission
// bits preserved. Symlinks are dereferenced and copied as regular files; other
// non-regular entries (devices, sockets) are skipped. src must be a directory.
func copyTree(src, dst string) error {
	src, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	src, err = filepath.EvalSymlinks(src)
	if err != nil {
		return fmt.Errorf("stat context %s: %w", src, err)
	}
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("stat context %s: %w", src, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("context %s is not a directory", src)
	}
	root, err := os.Open(src)
	if err != nil {
		return err
	}
	defer root.Close()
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
		if d.Type()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(path)
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			rel, err = filepath.Rel(src, resolved)
			if err != nil {
				return err
			}
			if !filepath.IsLocal(rel) {
				return fmt.Errorf("context link %q points outside the context", path)
			}
			info, err := os.Stat(resolved)
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return nil
			}
		} else if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(root, rel, target)
	})
}

// Open each resolved component beneath the same directory handle used for the copy.
func copyFile(root *os.File, rel, dst string) error {
	parent := root
	var file *os.File
	parts := strings.Split(rel, string(os.PathSeparator))
	for i, part := range parts {
		flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
		if i+1 < len(parts) {
			flags |= unix.O_DIRECTORY
		}
		fd, err := unix.Openat(int(parent.Fd()), part, flags, 0)
		if file != nil {
			file.Close()
		}
		if err != nil {
			return fmt.Errorf("open context file %q: %w", rel, err)
		}
		file = os.NewFile(uintptr(fd), part)
		parent = file
	}
	in := file
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected regular context file %q", rel)
	}
	perm := info.Mode().Perm()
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
