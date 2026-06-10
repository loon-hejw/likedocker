package cgroups

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// defaultRoot is the parent cgroup under which per-container cgroups live.
const defaultRoot = "/sys/fs/cgroup/likedocker"

// Cgroup is a single container's cgroup v2 directory.
type Cgroup struct {
	root string
	id   string
}

// path returns the cgroup directory, e.g. /sys/fs/cgroup/likedocker/<id>.
func (c *Cgroup) path() string {
	return filepath.Join(c.root, c.id)
}

// file returns the path of a control file inside the cgroup.
func (c *Cgroup) file(name string) string {
	return filepath.Join(c.path(), name)
}

// New creates a cgroup directory for the given container id under the default
// root. It requires cgroup v2 and root privileges.
//
// In cgroup v2, a child cgroup only exposes a controller's interface files
// (memory.max, cpu.max, ...) when that controller is enabled in the parent's
// cgroup.subtree_control. New therefore ensures the parent root exists and
// delegates the cpu and memory controllers to its children before creating the
// per-container directory.
func New(id string) (*Cgroup, error) {
	c := &Cgroup{root: defaultRoot, id: id}
	if err := os.MkdirAll(c.root, 0755); err != nil {
		return nil, fmt.Errorf("create cgroup root %s: %w", c.root, err)
	}
	if err := c.enableControllers(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(c.path(), 0755); err != nil {
		return nil, fmt.Errorf("create cgroup %s: %w", c.path(), err)
	}
	return c, nil
}

// FromID returns a Cgroup handle for an existing container id without creating
// any directory. Use it for teardown (Delete) of a previously created cgroup.
func FromID(id string) *Cgroup {
	return &Cgroup{root: defaultRoot, id: id}
}

// enableControllers writes to the root cgroup's cgroup.subtree_control so that
// child cgroups gain cpu and memory interface files. Writing controllers that
// are already enabled is a no-op for the kernel.
func (c *Cgroup) enableControllers() error {
	subtree := filepath.Join(c.root, "cgroup.subtree_control")
	if err := os.WriteFile(subtree, []byte("+cpu +memory"), 0644); err != nil {
		return fmt.Errorf("enable controllers in %s: %w", subtree, err)
	}
	return nil
}

// SetMemory sets memory.max from a human-readable size like "256m".
func (c *Cgroup) SetMemory(value string) error {
	bytes, err := parseMemory(value)
	if err != nil {
		return err
	}
	if err := os.WriteFile(c.file("memory.max"), []byte(strconv.FormatInt(bytes, 10)), 0644); err != nil {
		return fmt.Errorf("write memory.max: %w", err)
	}
	return nil
}

// SetCPU sets cpu.max from a CPU limit like "0.5" or "50%".
func (c *Cgroup) SetCPU(value string) error {
	maxv, err := parseCPU(value)
	if err != nil {
		return err
	}
	if err := os.WriteFile(c.file("cpu.max"), []byte(maxv), 0644); err != nil {
		return fmt.Errorf("write cpu.max: %w", err)
	}
	return nil
}

// AddProcess moves the process with the given pid into this cgroup by writing
// to cgroup.procs.
func (c *Cgroup) AddProcess(pid int) error {
	if err := os.WriteFile(c.file("cgroup.procs"), []byte(strconv.Itoa(pid)), 0644); err != nil {
		return fmt.Errorf("add pid %d to cgroup: %w", pid, err)
	}
	return nil
}

// Delete removes the cgroup directory. Safe to call during cleanup; the cgroup
// must have no member processes (the container process has exited by then).
func (c *Cgroup) Delete() error {
	if err := os.Remove(c.path()); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove cgroup %s: %w", c.path(), err)
	}
	return nil
}
