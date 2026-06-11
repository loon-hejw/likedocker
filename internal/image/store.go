// Package image manages container images: on-disk layout, tar import, and
// overlayfs mounting.
package image

import (
	"path/filepath"
	"strings"
)

// DefaultRoot is the default on-disk location for image and container data.
const DefaultRoot = "/var/lib/likedocker"

// Store is the on-disk image/container data store rooted at Root.
type Store struct {
	Root string
}

// NewStore returns a Store rooted at the given directory.
func NewStore(root string) *Store {
	return &Store{Root: root}
}

// DefaultStore returns a Store rooted at DefaultRoot.
func DefaultStore() *Store {
	return &Store{Root: DefaultRoot}
}

// ImageDir returns <root>/images/<name>/<tag>.
func (s *Store) ImageDir(name, tag string) string {
	return filepath.Join(s.Root, "images", name, tag)
}

// LayerDir returns the read-only rootfs layer directory for an image.
func (s *Store) LayerDir(name, tag string) string {
	return filepath.Join(s.ImageDir(name, tag), "layer")
}

// ManifestPath returns the manifest.json path for an image.
func (s *Store) ManifestPath(name, tag string) string {
	return filepath.Join(s.ImageDir(name, tag), "manifest.json")
}

// ImageManifestPath returns the likedocker manifest path for an image.
func (s *Store) ImageManifestPath(name, tag string) string {
	return filepath.Join(s.ImageDir(name, tag), "manifest.json")
}

// LayerPath returns the content-addressed directory for a layer's diffID.
// A leading "sha256:" algorithm prefix is accepted and stripped.
func (s *Store) LayerPath(diffID string) string {
	hex := diffID
	if i := strings.Index(diffID, ":"); i >= 0 {
		hex = diffID[i+1:]
	}
	return filepath.Join(s.Root, "layers", "sha256", hex)
}

// ContainerDir returns <root>/containers/<id>.
func (s *Store) ContainerDir(id string) string {
	return filepath.Join(s.Root, "containers", id)
}

// ParseImageRef splits "name:tag" into name and tag. A missing or empty tag
// defaults to "latest".
func ParseImageRef(ref string) (string, string) {
	i := strings.LastIndex(ref, ":")
	if i < 0 || i == len(ref)-1 {
		return strings.TrimSuffix(ref, ":"), "latest"
	}
	return ref[:i], ref[i+1:]
}
