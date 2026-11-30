package snapshot

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Each archive begins with the identity of the runtime that created its native environment.
func Pack(output io.Writer, dir, identity string) error {
	return PackFiltered(output, dir, identity, nil)
}

// PackFiltered skips entire private subtrees before opening their contents.
func PackFiltered(output io.Writer, dir, identity string, skip func(string) bool) error {
	gz := gzip.NewWriter(output)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "runtime", Mode: 0600, Size: int64(len(identity))}); err != nil {
		return err
	}
	if _, err := io.WriteString(tw, identity); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if skip != nil && skip(name) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		var link string
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			link, err = root.Readlink(name)
			if err != nil {
				return err
			}
			if !localLink(name, link) {
				return fmt.Errorf("workspace link leaves the workspace: %s", name)
			}
		case !info.IsDir() && !info.Mode().IsRegular():
			return fmt.Errorf("cannot snapshot special file %s", name)
		}
		header, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		header.Name = "workspace/" + name
		if err = tw.WriteHeader(header); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(tw, f)
		return errors.Join(err, f.Close())
	})
	return errors.Join(err, tw.Close(), gz.Close())
}

func localLink(name, target string) bool {
	return target != "" && !path.IsAbs(target) && filepath.IsLocal(path.Join(path.Dir(name), target))
}

// Unpack only writes into a new, private directory. Publish it after gzip integrity checks.
func Unpack(input io.Reader, dir, identity string) error {
	gz, err := gzip.NewReader(input)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	h, err := tr.Next()
	if err != nil {
		return err
	}
	if h.Name != "runtime" || h.Typeflag != tar.TypeReg || h.Size != int64(len(identity)) {
		return errors.New("invalid snapshot identity")
	}
	marker, err := io.ReadAll(tr)
	if err != nil {
		return err
	}
	if string(marker) != identity {
		return errors.New("snapshot task or runtime version mismatch")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	type directory struct {
		name  string
		mode  fs.FileMode
		mtime time.Time
	}
	var directories []directory
	for {
		h, err = tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name, ok := strings.CutPrefix(h.Name, "workspace/")
		if !ok || name == "." || !fs.ValidPath(name) {
			return fmt.Errorf("invalid snapshot path %q", h.Name)
		}
		if err = root.MkdirAll(path.Dir(name), 0700); err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err = root.MkdirAll(name, 0700); err != nil {
				return err
			}
			directories = append(directories, directory{name, fs.FileMode(h.Mode).Perm(), h.ModTime})
		case tar.TypeSymlink:
			if !localLink(name, h.Linkname) {
				return fmt.Errorf("invalid snapshot link %s", name)
			}
			if err = root.Symlink(h.Linkname, name); err != nil {
				return err
			}
		case tar.TypeReg:
			f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if err == nil {
				err = f.Chmod(fs.FileMode(h.Mode).Perm())
			}
			if err = errors.Join(err, f.Close()); err != nil {
				return err
			}
			if err = root.Chtimes(name, h.ModTime, h.ModTime); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported snapshot entry %s", name)
		}
	}
	if _, err = io.Copy(io.Discard, gz); err != nil {
		return err
	}
	// A read-only parent can only be restored after its children have been written.
	for i := len(directories) - 1; i >= 0; i-- {
		d := directories[i]
		if err = root.Chtimes(d.name, d.mtime, d.mtime); err != nil {
			return err
		}
		if err = root.Chmod(d.name, d.mode); err != nil {
			return err
		}
	}
	return nil
}
