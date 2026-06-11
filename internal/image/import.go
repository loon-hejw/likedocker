package image

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Import extracts a rootfs tar (optionally gzip-compressed) as a single
// content-addressed layer and writes a likedocker manifest for name:tag.
func (s *Store) Import(tarPath, name, tag string) error {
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

	diffID, err := s.StoreLayer(r)
	if err != nil {
		return fmt.Errorf("store layer: %w", err)
	}

	return s.WriteImageManifest(ImageManifest{
		Name: name, Tag: tag, Registry: "local", Platform: "local",
		Layers: []string{diffID}, PulledAt: time.Now().UTC(),
	})
}

// StoreLayer extracts an uncompressed tar stream into a content-addressed
// layer directory, returning the diffID ("sha256:<hex>"). Extraction happens
// in a temp dir that is atomically renamed into place; an already-present
// layer with the same diffID is reused (the temp dir is discarded).
func (s *Store) StoreLayer(tarStream io.Reader) (string, error) {
	base := filepath.Join(s.Root, "layers", "sha256")
	if err := os.MkdirAll(base, 0755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(base, ".tmp-")
	if err != nil {
		return "", err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(tmp)
		}
	}()

	h := sha256.New()
	if err := ExtractTar(io.TeeReader(tarStream, h), tmp); err != nil {
		return "", err
	}
	diffID := "sha256:" + fmt.Sprintf("%x", h.Sum(nil))

	final := s.LayerPath(diffID)
	if _, err := os.Stat(final); err == nil {
		return diffID, nil // already have this layer
	}
	if err := os.Rename(tmp, final); err != nil {
		return "", fmt.Errorf("finalize layer: %w", err)
	}
	committed = true
	return diffID, nil
}

// StoreLayerKnown is like StoreLayer but for callers (registry) that already
// know the diffID from the source manifest. If the layer exists it is reused.
func (s *Store) StoreLayerKnown(diffID string, tarStream io.Reader) error {
	final := s.LayerPath(diffID)
	if _, err := os.Stat(final); err == nil {
		_, _ = io.Copy(io.Discard, tarStream) // drain so callers can move on
		return nil
	}
	base := filepath.Join(s.Root, "layers", "sha256")
	if err := os.MkdirAll(base, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(base, ".tmp-")
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err := ExtractTar(tarStream, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		return fmt.Errorf("finalize layer: %w", err)
	}
	committed = true
	return nil
}

// ExtractTar unpacks a tar stream into dest, rejecting any entry that would
// escape dest lexically or by following an existing symlinked parent.
// Character/block devices and FIFOs are skipped.
func ExtractTar(r io.Reader, dest string) error {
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
				return nil
			}
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to extract through symlinked parent %q", cur)
		}
	}
	return nil
}
