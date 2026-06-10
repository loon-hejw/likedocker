package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// DefaultRoot is the default on-disk location, matching the image store root.
const DefaultRoot = "/var/lib/likedocker"

// Store reads and writes container metadata under <root>/containers/<id>/.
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

// containerDir returns <root>/containers/<id>.
func (s *Store) containerDir(id string) string {
	return filepath.Join(s.Root, "containers", id)
}

// configPath returns the config.json path for a container.
func (s *Store) configPath(id string) string {
	return filepath.Join(s.containerDir(id), "config.json")
}

// Save writes the container's config.json, creating its directory if needed.
func (s *Store) Save(c *Container) error {
	if err := os.MkdirAll(s.containerDir(c.ID), 0755); err != nil {
		return fmt.Errorf("create container dir: %w", err)
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal container: %w", err)
	}
	if err := os.WriteFile(s.configPath(c.ID), data, 0644); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// Load reads a container's config.json by id.
func (s *Store) Load(id string) (*Container, error) {
	data, err := os.ReadFile(s.configPath(id))
	if err != nil {
		return nil, fmt.Errorf("load container %q: %w", id, err)
	}
	var c Container
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse container %q: %w", id, err)
	}
	return &c, nil
}

// List returns all stored containers. A missing containers/ dir means none.
func (s *Store) List() ([]*Container, error) {
	dir := filepath.Join(s.Root, "containers")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("list containers: %w", err)
	}
	var out []*Container
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		c, err := s.Load(e.Name())
		if err != nil {
			// Skip dirs without a valid config (e.g. partially removed).
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

// Remove deletes a container's entire directory (config + upper/work/merged).
func (s *Store) Remove(id string) error {
	if err := os.RemoveAll(s.containerDir(id)); err != nil {
		return fmt.Errorf("remove container %q: %w", id, err)
	}
	return nil
}
