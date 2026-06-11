package image

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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
