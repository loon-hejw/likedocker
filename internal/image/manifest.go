package image

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ImageManifest is likedocker's own per-image record (not an OCI manifest).
// Layers are diffIDs ordered bottom (base) to top.
type ImageManifest struct {
	Name       string    `json:"name"`
	Tag        string    `json:"tag"`
	Registry   string    `json:"registry"`
	Platform   string    `json:"platform"`
	Env        []string  `json:"env,omitempty"`
	Entrypoint []string  `json:"entrypoint,omitempty"`
	Cmd        []string  `json:"cmd,omitempty"`
	WorkingDir string    `json:"working_dir,omitempty"`
	Layers     []string  `json:"layers"`
	PulledAt   time.Time `json:"pulled_at"`
}

// WriteImageManifest persists m under the image's manifest path.
func (s *Store) WriteImageManifest(m ImageManifest) error {
	if err := os.MkdirAll(s.ImageDir(m.Name, m.Tag), 0755); err != nil {
		return fmt.Errorf("create image dir: %w", err)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}
	return os.WriteFile(s.ImageManifestPath(m.Name, m.Tag), data, 0644)
}

// ReadImageManifest loads the manifest for name:tag.
func (s *Store) ReadImageManifest(name, tag string) (ImageManifest, error) {
	var m ImageManifest
	data, err := os.ReadFile(s.ImageManifestPath(name, tag))
	if err != nil {
		return m, fmt.Errorf("read manifest %s:%s: %w", name, tag, err)
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("parse manifest %s:%s: %w", name, tag, err)
	}
	return m, nil
}

// ListImages returns all stored images by scanning <root>/images for manifests.
// It walks recursively so repository names containing slashes (e.g.
// "ghcr.io/user/repo") are handled correctly.
func (s *Store) ListImages() ([]ImageManifest, error) {
	root := filepath.Join(s.Root, "images")
	var out []ImageManifest
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil // images/ doesn't exist yet
			}
			return err
		}
		if d.IsDir() || d.Name() != "manifest.json" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil // skip unreadable
		}
		var m ImageManifest
		if err := json.Unmarshal(data, &m); err != nil {
			return nil // skip unparseable/partial
		}
		out = append(out, m)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveImage deletes the image's manifest dir. Shared layers are not GC'd.
func (s *Store) RemoveImage(name, tag string) error {
	if _, err := os.Stat(s.ImageManifestPath(name, tag)); err != nil {
		return fmt.Errorf("image %s:%s not found", name, tag)
	}
	return os.RemoveAll(s.ImageDir(name, tag))
}

// PruneLayers deletes content-addressed layer directories under
// layers/sha256 that are not referenced by any image manifest. It returns the
// diffID hexes removed and the total bytes reclaimed. A missing layers dir is
// not an error.
func (s *Store) PruneLayers() (removed []string, freed int64, err error) {
	imgs, err := s.ListImages()
	if err != nil {
		return nil, 0, err
	}
	inUse := map[string]bool{}
	for _, m := range imgs {
		for _, diffID := range m.Layers {
			inUse[layerHex(diffID)] = true
		}
	}

	layersDir := filepath.Join(s.Root, "layers", "sha256")
	entries, rerr := os.ReadDir(layersDir)
	if rerr != nil {
		if os.IsNotExist(rerr) {
			return nil, 0, nil
		}
		return nil, 0, rerr
	}
	for _, e := range entries {
		if !e.IsDir() || inUse[e.Name()] {
			continue
		}
		dir := filepath.Join(layersDir, e.Name())
		size, derr := dirSize(dir)
		if derr != nil {
			return removed, freed, derr
		}
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			return removed, freed, rmErr
		}
		removed = append(removed, e.Name())
		freed += size
	}
	return removed, freed, nil
}

// layerHex strips a leading "sha256:" (or any "alg:") prefix from a diffID.
func layerHex(diffID string) string {
	if i := strings.Index(diffID, ":"); i >= 0 {
		return diffID[i+1:]
	}
	return diffID
}

// dirSize sums the sizes of all regular files under dir.
func dirSize(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		total += info.Size()
		return nil
	})
	return total, err
}
