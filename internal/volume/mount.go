package volume

import (
	"fmt"
	"strings"
)

// Mount is a resolved bind mount: a host-side Source directory bound to the
// container path Target.
type Mount struct {
	Named  bool   `json:"named,omitempty"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// Resolve parses a -v spec "source:target" into a Mount. If source begins with
// "/" it is a host path used directly; otherwise it is a named volume, which is
// created on demand and resolved to its backing directory. Target must be an
// absolute path.
func (s *Store) Resolve(spec string) (Mount, error) {
	i := strings.Index(spec, ":")
	if i < 0 {
		return Mount{}, fmt.Errorf("invalid volume spec %q (want source:target)", spec)
	}
	src := spec[:i]
	target := spec[i+1:]
	if src == "" {
		return Mount{}, fmt.Errorf("invalid volume spec %q: empty source", spec)
	}
	if target == "" || !strings.HasPrefix(target, "/") {
		return Mount{}, fmt.Errorf("invalid volume spec %q: target must be an absolute path", spec)
	}

	if strings.HasPrefix(src, "/") {
		// Host bind mount.
		return Mount{Source: src, Target: target}, nil
	}

	// Named volume: create on demand, resolve to its directory.
	if err := s.Create(src); err != nil {
		return Mount{}, err
	}
	return Mount{Named: true, Source: s.Path(src), Target: target}, nil
}
