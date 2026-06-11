package image

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Manifest holds image metadata persisted alongside the layer.
type Manifest struct {
	Name      string    `json:"name"`
	Tag       string    `json:"tag"`
	CreatedAt time.Time `json:"created_at"`
}

// Import extracts a rootfs tar (optionally gzip-compressed) into the image's
// layer directory and writes a manifest.
func (s *Store) Import(tarPath, name, tag string) error {
	layerDir := s.LayerDir(name, tag)
	if err := os.MkdirAll(layerDir, 0755); err != nil {
		return fmt.Errorf("create layer dir: %w", err)
	}

	f, err := os.Open(tarPath)
	if err != nil {
		return fmt.Errorf("open tar: %w", err)
	}
	defer f.Close()

	var r io.Reader = f
	if strings.HasSuffix(tarPath, ".gz") || strings.HasSuffix(tarPath, ".tgz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return fmt.Errorf("gzip reader: %w", err)
		}
		defer gz.Close()
		r = gz
	}

	if err := extractTar(r, layerDir); err != nil {
		return fmt.Errorf("extract tar: %w", err)
	}

	m := Manifest{Name: name, Tag: tag, CreatedAt: time.Now().UTC()}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}
	if err := os.WriteFile(s.ManifestPath(name, tag), data, 0644); err != nil {
		return fmt.Errorf("write manifest: %w", err)
	}
	return nil
}

// ensureNoSymlinkInParents verifies that no existing path segment between dest
// and target is a symlink, preventing extraction from following a malicious
// symlink out of dest. dest must be the cleaned destination root.
func ensureNoSymlinkInParents(dest, target string) error {
	rel, err := filepath.Rel(dest, target)
	if err != nil {
		return err
	}
	cur := dest
	parts := strings.Split(filepath.Dir(rel), string(os.PathSeparator))
	for _, p := range parts {
		if p == "" || p == "." {
			continue
		}
		cur = filepath.Join(cur, p)
		fi, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return nil // remaining segments don't exist yet; safe
			}
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to extract through symlinked parent %q", cur)
		}
	}
	return nil
}

// extractTar unpacks a tar stream into dest, rejecting any entry whose path
// would escape dest (path traversal protection). Character/block devices and
// FIFOs are skipped — a minimal rootfs ships a static /dev and these need
// mknod privileges we avoid here.
func extractTar(r io.Reader, dest string) error {
	cleanDest := filepath.Clean(dest)
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		target := filepath.Join(dest, hdr.Name)
		if target != cleanDest && !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
			return fmt.Errorf("illegal path in tar: %q", hdr.Name)
		}

		if err := ensureNoSymlinkInParents(cleanDest, target); err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, os.FileMode(hdr.Mode)); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode))
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
		case tar.TypeSymlink:
			os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		case tar.TypeLink:
			linkTarget := filepath.Join(dest, hdr.Linkname)
			if linkTarget != cleanDest && !strings.HasPrefix(linkTarget, cleanDest+string(os.PathSeparator)) {
				return fmt.Errorf("illegal hardlink target in tar: %q", hdr.Linkname)
			}
			os.Remove(target)
			if err := os.Link(linkTarget, target); err != nil {
				return err
			}
		default:
			// Skip unsupported types (devices, FIFOs).
		}
	}
	return nil
}
