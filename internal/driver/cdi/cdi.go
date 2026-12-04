// Package cdi parses and validates Container Device Interface (CDI v0.6-v0.8)
// JSON specifications for non-privileged GPU / accelerator attachment.
// It fails closed on hooks, writable host bind mounts, or path traversal.
package cdi

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// DefaultSpecDirs are the standard CDI specification search directories.
var DefaultSpecDirs = []string{"/etc/cdi", "/var/run/cdi"}

var (
	vendorRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?$`)
	classRe  = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?$`)
	nameRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]*$`)
)

// Spec is a CDI JSON specification (v0.6.0 - v0.8.0).
type Spec struct {
	Version        string         `json:"cdiVersion"`
	Kind           string         `json:"kind"`
	Devices        []Device       `json:"devices"`
	ContainerEdits ContainerEdits `json:"containerEdits,omitempty"`
}

// Device describes one named CDI device inside a Spec.
type Device struct {
	Name           string         `json:"name"`
	ContainerEdits ContainerEdits `json:"containerEdits,omitempty"`
}

// ContainerEdits describes device nodes, read-only mounts, and environment variables.
type ContainerEdits struct {
	Env         []string          `json:"env,omitempty"`
	DeviceNodes []DeviceNode      `json:"deviceNodes,omitempty"`
	Mounts      []Mount           `json:"mounts,omitempty"`
	Hooks       []json.RawMessage `json:"hooks,omitempty"`
}

// DeviceNode describes a character/block device node under /dev/.
type DeviceNode struct {
	Path          string `json:"path"`
	HostPath      string `json:"hostPath,omitempty"`
	Type          string `json:"type,omitempty"`
	Major         *int64 `json:"major,omitempty"`
	Minor         *int64 `json:"minor,omitempty"`
	FileMode      *int64 `json:"fileMode,omitempty"`
	Permissions   string `json:"permissions,omitempty"`
	UID           *int64 `json:"uid,omitempty"`
	GID           *int64 `json:"gid,omitempty"`
}

// Mount describes a read-only library/driver mount from host to container.
type Mount struct {
	HostPath      string   `json:"hostPath"`
	ContainerPath string   `json:"containerPath"`
	Type          string   `json:"type,omitempty"`
	Options       []string `json:"options,omitempty"`
}

// ValidDeviceID reports whether id is a valid fully-qualified CDI device ID
// of the form "<vendor>/<class>=<name>".
func ValidDeviceID(id string) bool {
	kind, name, ok := strings.Cut(id, "=")
	if !ok || !nameRe.MatchString(name) || strings.Contains(name, "..") {
		return false
	}
	return validKind(kind)
}

func validKind(kind string) bool {
	vendor, class, ok := strings.Cut(kind, "/")
	if !ok || strings.Contains(class, "/") {
		return false
	}
	return vendorRe.MatchString(vendor) && classRe.MatchString(class)
}

func cleanAbsPath(p string) bool {
	return filepath.IsAbs(p) && filepath.Clean(p) == p && !strings.ContainsRune(p, 0) && !strings.Contains(p, "..")
}

func validateEdits(e ContainerEdits) error {
	if len(e.Hooks) > 0 {
		return errors.New("CDI hooks are not permitted in non-privileged sandboxes")
	}
	for _, env := range e.Env {
		if !strings.Contains(env, "=") || strings.ContainsRune(env, 0) {
			return fmt.Errorf("invalid CDI env entry %q", env)
		}
	}
	for _, d := range e.DeviceNodes {
		if !cleanAbsPath(d.Path) || !strings.HasPrefix(d.Path, "/dev/") {
			return fmt.Errorf("CDI device node must be under /dev/: %q", d.Path)
		}
		if d.HostPath != "" && (!cleanAbsPath(d.HostPath) || !strings.HasPrefix(d.HostPath, "/dev/")) {
			return fmt.Errorf("CDI host device path must be under /dev/: %q", d.HostPath)
		}
		if d.Type != "" && d.Type != "c" && d.Type != "b" {
			return fmt.Errorf("unsupported CDI device node type %q", d.Type)
		}
		for _, ch := range d.Permissions {
			if ch != 'r' && ch != 'w' && ch != 'm' {
				return fmt.Errorf("invalid CDI device permissions %q", d.Permissions)
			}
		}
	}
	for _, m := range e.Mounts {
		if !cleanAbsPath(m.HostPath) || !cleanAbsPath(m.ContainerPath) || m.ContainerPath == "/" {
			return fmt.Errorf("invalid CDI mount paths %q -> %q", m.HostPath, m.ContainerPath)
		}
		if slices.Contains(m.Options, "rw") || slices.Contains(m.Options, "dev") || slices.Contains(m.Options, "suid") {
			return fmt.Errorf("CDI mount %q contains disallowed mount option", m.ContainerPath)
		}
		if !slices.Contains(m.Options, "ro") {
			return fmt.Errorf("CDI mount %q must be read-only (ro)", m.ContainerPath)
		}
	}
	return nil
}

// Registry holds validated CDI specs indexed by device ID.
type Registry struct {
	specs   map[string]Spec
	devices map[string]ContainerEdits
}

// Load reads and validates all *.json CDI specs from dirs (defaulting to DefaultSpecDirs).
func Load(dirs ...string) (*Registry, error) {
	if len(dirs) == 0 {
		dirs = DefaultSpecDirs
	}
	r := &Registry{
		specs:   map[string]Spec{},
		devices: map[string]ContainerEdits{},
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				return nil, err
			}
			var spec Spec
			if err := json.Unmarshal(raw, &spec); err != nil {
				return nil, fmt.Errorf("parse CDI spec %s: %w", entry.Name(), err)
			}
			if err := r.Add(spec); err != nil {
				return nil, fmt.Errorf("invalid CDI spec %s: %w", entry.Name(), err)
			}
		}
	}
	return r, nil
}

// Add validates and registers a CDI spec.
func (r *Registry) Add(spec Spec) error {
	if !strings.HasPrefix(spec.Version, "0.6.") && !strings.HasPrefix(spec.Version, "0.7.") && !strings.HasPrefix(spec.Version, "0.8.") {
		return fmt.Errorf("unsupported cdiVersion %q", spec.Version)
	}
	if !validKind(spec.Kind) {
		return fmt.Errorf("invalid CDI kind %q", spec.Kind)
	}
	if err := validateEdits(spec.ContainerEdits); err != nil {
		return err
	}
	if _, dup := r.specs[spec.Kind]; dup {
		return fmt.Errorf("duplicate CDI spec kind %q", spec.Kind)
	}
	r.specs[spec.Kind] = spec
	for _, dev := range spec.Devices {
		id := spec.Kind + "=" + dev.Name
		if !ValidDeviceID(id) {
			return fmt.Errorf("invalid CDI device ID %q", id)
		}
		if err := validateEdits(dev.ContainerEdits); err != nil {
			return fmt.Errorf("device %s: %w", id, err)
		}
		if _, dup := r.devices[id]; dup {
			return fmt.Errorf("duplicate CDI device %q", id)
		}
		r.devices[id] = dev.ContainerEdits
	}
	return nil
}

// Resolve merges global and per-device ContainerEdits for the requested CDI device IDs.
func (r *Registry) Resolve(deviceIDs []string) (ContainerEdits, error) {
	var merged ContainerEdits
	seenKind := map[string]bool{}
	seenDev := map[string]bool{}
	for _, id := range deviceIDs {
		if !ValidDeviceID(id) {
			return ContainerEdits{}, fmt.Errorf("invalid CDI device ID %q", id)
		}
		if seenDev[id] {
			continue
		}
		seenDev[id] = true
		devEdits, ok := r.devices[id]
		if !ok {
			return ContainerEdits{}, fmt.Errorf("unknown CDI device %q", id)
		}
		kind, _, _ := strings.Cut(id, "=")
		if !seenKind[kind] {
			seenKind[kind] = true
			spec := r.specs[kind]
			merged.Env = append(merged.Env, spec.ContainerEdits.Env...)
			merged.DeviceNodes = append(merged.DeviceNodes, spec.ContainerEdits.DeviceNodes...)
			merged.Mounts = append(merged.Mounts, spec.ContainerEdits.Mounts...)
		}
		merged.Env = append(merged.Env, devEdits.Env...)
		merged.DeviceNodes = append(merged.DeviceNodes, devEdits.DeviceNodes...)
		merged.Mounts = append(merged.Mounts, devEdits.Mounts...)
	}
	return merged, nil
}

// GPUCount returns the number of registered CDI devices whose class is "gpu".
func (r *Registry) GPUCount() int {
	n := 0
	for id := range r.devices {
		kind, _, _ := strings.Cut(id, "=")
		if strings.HasSuffix(kind, "/gpu") {
			n++
		}
	}
	return n
}
