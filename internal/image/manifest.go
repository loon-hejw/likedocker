package image

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ImageManifest is likedocker's own per-image record (not an OCI manifest).
// Layers are diffIDs ordered bottom (base) to top.
type ImageManifest struct {
	Name     string    `json:"name"`
	Tag      string    `json:"tag"`
	Registry string    `json:"registry"`
	Platform string    `json:"platform"`
	Layers   []string  `json:"layers"`
	PulledAt time.Time `json:"pulled_at"`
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

// ListImages returns all stored images by scanning <root>/images/<name>/<tag>.
func (s *Store) ListImages() ([]ImageManifest, error) {
	root := filepath.Join(s.Root, "images")
	names, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []ImageManifest
	for _, n := range names {
		if !n.IsDir() {
			continue
		}
		tags, err := os.ReadDir(filepath.Join(root, n.Name()))
		if err != nil {
			return nil, err
		}
		for _, tg := range tags {
			if !tg.IsDir() {
				continue
			}
			m, err := s.ReadImageManifest(n.Name(), tg.Name())
			if err != nil {
				continue // skip unreadable/partial entries
			}
			out = append(out, m)
		}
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
