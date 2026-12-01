// Package cachemount manages node-local, project-scoped package manager caches.
package cachemount

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/hejw/likedocker/internal/core/filetree"
	"github.com/hejw/likedocker/internal/core/safefs"
	"github.com/hejw/likedocker/internal/core/storage"
	"golang.org/x/sys/unix"
)

const Format = "likedocker-dependencies-v1"

type Mount struct {
	Tool     string `json:"tool" yaml:"tool"`
	Mode     string `json:"mode" yaml:"mode"`
	Lockfile string `json:"lockfile" yaml:"lockfile"`
}

func (m Mount) Target() string { return "/cache/" + m.Tool }

func (m Mount) Variable() string {
	switch m.Tool {
	case "pip":
		return "PIP_CACHE_DIR"
	case "npm":
		return "npm_config_cache"
	case "gomod":
		return "GOMODCACHE"
	}
	return ""
}

// Parse accepts the CLI spelling TOOL:MODE:WORKSPACE_LOCKFILE.
func Parse(value string) (Mount, error) {
	parts := strings.SplitN(value, ":", 3)
	if len(parts) != 3 {
		return Mount{}, errors.New("expected tool:readonly|locked:lockfile")
	}
	m := Mount{Tool: parts[0], Mode: parts[1], Lockfile: parts[2]}
	return m, Validate("cli", []Mount{m})
}

func Validate(project string, mounts []Mount) error {
	if len(mounts) == 0 {
		return nil
	}
	if strings.TrimSpace(project) == "" || strings.ContainsRune(project, 0) {
		return errors.New("cache mounts require a project scope")
	}
	seen := map[string]bool{}
	for _, m := range mounts {
		if m.Variable() == "" || (m.Mode != "readonly" && m.Mode != "locked") || !fs.ValidPath(m.Lockfile) || m.Lockfile == "." || strings.ContainsRune(m.Lockfile, 0) {
			return errors.New("cache mount requires pip, npm or gomod, readonly or locked mode, and a workspace-relative lockfile")
		}
		if seen[m.Tool] {
			return fmt.Errorf("duplicate cache mount %s", m.Tool)
		}
		seen[m.Tool] = true
	}
	return nil
}

type Scope struct{ Tenant, Owner, Project, Runtime string }

type Lease struct {
	Mount
	Dir  string
	key  string
	lock *os.File
}

type Set struct {
	Entries  []Lease
	checkout string
}

func FileDigest(workspace string, permitted func(string) bool) func(string) (string, error) {
	return func(path string) (string, error) {
		root, err := os.OpenRoot(workspace)
		if err != nil {
			return "", err
		}
		defer root.Close()
		f, err := safefs.OpenReadChecked(root, path, permitted)
		if err != nil {
			return "", err
		}
		defer f.Close()
		h := sha256.New()
		_, err = io.Copy(h, f)
		return hex.EncodeToString(h.Sum(nil)), err
	}
}

func lockKey(ctx context.Context, path string, mode int) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	for {
		err = unix.Flock(int(f.Fd()), mode|unix.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
	}
}

// Acquire stages private checkouts. The lock order is stable across independent processes.
func Acquire(ctx context.Context, base string, scope Scope, mounts []Mount, digest func(string) (string, error)) (*Set, error) {
	if err := Validate(scope.Project, mounts); err != nil {
		return nil, err
	}
	s := &Set{}
	if len(mounts) == 0 {
		return s, nil
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(base, "checkout-")
	if err != nil {
		return nil, err
	}
	s.checkout = tmp
	done := false
	defer func() {
		if !done {
			s.Close()
		}
	}()
	ordered := slices.Clone(mounts)
	slices.SortFunc(ordered, func(a, b Mount) int { return strings.Compare(a.Tool, b.Tool) })
	for _, m := range ordered {
		sum, err := digest(m.Lockfile)
		if err != nil {
			return nil, fmt.Errorf("cache lockfile %s: %w", m.Lockfile, err)
		}
		if raw, e := hex.DecodeString(sum); e != nil || len(raw) != sha256.Size {
			return nil, errors.New("invalid cache lockfile digest")
		}
		parts := []string{scope.Tenant, scope.Owner, scope.Project, runtime.GOOS, runtime.GOARCH, scope.Runtime, m.Tool, m.Lockfile, sum}
		key := filepath.Join(base, fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\x00")))))
		if err = os.MkdirAll(key, 0700); err != nil {
			return nil, err
		}
		entry := Lease{Mount: m, Dir: filepath.Join(tmp, m.Tool), key: key}
		mode := unix.LOCK_SH
		if m.Mode == "locked" {
			mode = unix.LOCK_EX
		}
		lock, err := lockKey(ctx, filepath.Join(key, "lock"), mode)
		if err != nil {
			return nil, err
		}
		if m.Mode == "locked" {
			entry.lock = lock
		}
		s.Entries = append(s.Entries, entry)
		err = entry.restore()
		if m.Mode == "readonly" {
			err = errors.Join(err, lock.Close())
		}
		if err != nil {
			return nil, err
		}
	}
	done = true
	return s, nil
}

func (e Lease) restore() error {
	if err := os.Mkdir(e.Dir, 0700); err != nil {
		return err
	}
	var head string
	err := storage.ReadJSON(filepath.Join(e.key, "head"), &head)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	raw, err := hex.DecodeString(head)
	if err != nil || len(raw) != sha256.Size {
		return errors.New("invalid cache generation")
	}
	obj, err := os.Open(filepath.Join(e.key, head+".tar.gz"))
	if err != nil {
		return err
	}
	h := sha256.New()
	err = filetree.Unpack(io.TeeReader(obj, h), e.Dir, Format)
	if err = errors.Join(err, obj.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != head {
		return errors.New("cache generation digest mismatch")
	}
	return nil
}

func (s *Set) Close() error {
	var err error
	if s.checkout != "" {
		err = filetree.RemoveTree(s.checkout)
	}
	for _, e := range s.Entries {
		if e.lock != nil {
			err = errors.Join(err, e.lock.Close())
		}
	}
	return err
}

func (s *Set) Publish() error {
	for _, entry := range s.Entries {
		if entry.Mode == "locked" {
			if err := entry.publish(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e Lease) publish() error {
	tmp, err := os.CreateTemp(e.key, ".generation-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	if err = filetree.Pack(io.MultiWriter(tmp, h), e.Dir, Format); err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if err = os.Rename(tmp.Name(), filepath.Join(e.key, sum+".tar.gz")); err != nil {
		return err
	}
	if err = storage.WriteJSON(filepath.Join(e.key, "head"), sum, 0700, 0600); err != nil {
		return err
	}
	// Readers finish restoring under the shared key lock. Only the published
	// archive is needed, including after interrupted writes to this key.
	files, err := os.ReadDir(e.key)
	if err != nil {
		return err
	}
	for _, f := range files {
		name := f.Name()
		if name != sum+".tar.gz" && (strings.HasSuffix(name, ".tar.gz") || strings.HasPrefix(name, ".generation-")) {
			if err = os.Remove(filepath.Join(e.key, name)); err != nil {
				return err
			}
		}
	}
	return nil
}
