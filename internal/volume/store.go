// Package volume manages named data volumes and resolves -v mount specs into
// bind-mount sources/targets.
package volume

import (
	"errors"
	"fmt"
	"github.com/hejw/likedocker/internal/core/userns"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"

	"github.com/hejw/likedocker/internal/core/storage"
)

// DefaultRoot is the default on-disk location, matching the other stores.
const DefaultRoot = storage.DefaultRoot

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

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// checkedPath accepts only direct volume directories, including a new name.
func (s *Store) checkedPath(name string) (string, error) {
	if !validName.MatchString(name) {
		return "", fmt.Errorf("invalid volume name %q", name)
	}
	path := s.Path(name)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("volume %q is not a directory", name)
	}
	return path, nil
}

// Create makes the named volume's directory. It is idempotent.
func (s *Store) Create(name string) error {
	path, err := s.checkedPath(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.volumesDir(), 0755); err != nil {
		return err
	}
	if err := os.Mkdir(path, 0755); errors.Is(err, os.ErrExist) {
		_, err = s.checkedPath(name)
		return err
	} else if err != nil {
		return fmt.Errorf("create volume %q: %w", name, err)
	}
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		if err := os.Chown(path, userns.ServiceUID, userns.ServiceUID); err != nil {
			return errors.Join(err, os.Remove(path))
		}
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
	path, err := s.checkedPath(name)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("remove volume %q: %w", name, err)
	}
	return nil
}
