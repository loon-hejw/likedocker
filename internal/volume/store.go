// Package volume manages named data volumes and resolves -v mount specs into
// bind-mount sources/targets.
package volume

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// DefaultRoot is the default on-disk location, matching the other stores.
const DefaultRoot = "/var/lib/likedocker"

// Store manages named volumes under <root>/volumes/<name>/.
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

func (s *Store) volumesDir() string {
	return filepath.Join(s.Root, "volumes")
}

// Path returns the directory backing the named volume.
func (s *Store) Path(name string) string {
	return filepath.Join(s.volumesDir(), name)
}

// Create makes the named volume's directory. It is idempotent.
func (s *Store) Create(name string) error {
	if name == "" {
		return fmt.Errorf("volume name must not be empty")
	}
	if err := os.MkdirAll(s.Path(name), 0755); err != nil {
		return fmt.Errorf("create volume %q: %w", name, err)
	}
	return nil
}

// List returns the names of all volumes, sorted. A missing volumes/ dir means
// none.
func (s *Store) List() ([]string, error) {
	entries, err := os.ReadDir(s.volumesDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("list volumes: %w", err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// Remove deletes a named volume and its data.
func (s *Store) Remove(name string) error {
	if err := os.RemoveAll(s.Path(name)); err != nil {
		return fmt.Errorf("remove volume %q: %w", name, err)
	}
	return nil
}
