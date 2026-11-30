//go:build darwin || linux

package native

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/project"
	"github.com/hejw/likedocker/sandbox/internal/snapshot"
	"github.com/hejw/likedocker/sandbox/internal/wire"
	"golang.org/x/sys/unix"
)

type Manager struct {
	runtimeDir, tasksDir, version string
	profiles                      map[string]snapshot.Profile
}

type Task struct {
	Project *project.Ref `json:"project,omitempty"`
	ID      string       `json:"id"`
	State   string       `json:"state"`
	Storage string       `json:"storage"`
	Network string       `json:"network"`
	Runtime string       `json:"runtime"`
}

func Open(bundle string) (*Manager, error) {
	bundle, err := filepath.EvalSymlinks(bundle)
	if err != nil {
		return nil, err
	}
	m := &Manager{runtimeDir: filepath.Join(bundle, "runtime"), tasksDir: filepath.Join(bundle, "data", "tasks")}
	b, err := os.ReadFile(filepath.Join(m.runtimeDir, "sources.lock"))
	if err != nil {
		return nil, fmt.Errorf("open the complete %s release (missing runtime/sources.lock): %w", runtime.GOOS, err)
	}
	m.version = fmt.Sprintf("%s-%s-v1-%x", runtime.GOOS, runtime.GOARCH, sha256.Sum256(b))
	cfg, err := os.ReadFile(filepath.Join(bundle, "config.json"))
	if err == nil {
		var c struct {
			Storage map[string]snapshot.Profile `json:"storage"`
		}
		if err = json.Unmarshal(cfg, &c); err != nil {
			return nil, err
		}
		m.profiles = c.Storage
		for name, p := range m.profiles {
			if name == "" || name == "local" {
				return nil, fmt.Errorf("reserved storage profile %q", name)
			}
			if err = p.Validate(); err != nil {
				return nil, fmt.Errorf("profile %s: %w", name, err)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err = os.MkdirAll(m.tasksDir, 0700); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) path(id string) string { return filepath.Join(m.tasksDir, id) }

func save(dir string, t Task) error {
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".state-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "task.json"))
}

func (m *Manager) load(id string) (Task, error) {
	var t Task
	if !wire.ValidID(id) {
		return t, errors.New("invalid task ID")
	}
	b, err := os.ReadFile(filepath.Join(m.path(id), "task.json"))
	if err != nil {
		return t, err
	}
	if err = json.Unmarshal(b, &t); err != nil {
		return t, err
	}
	if t.ID != id || t.Runtime != m.version {
		return t, errors.New("task metadata or runtime version mismatch")
	}
	return t, nil
}

func (m *Manager) Running(id string) (Task, error) {
	t, err := m.load(id)
	if err == nil && t.State != "running" {
		err = fmt.Errorf("task %s is %s", id, t.State)
	}
	return t, err
}

// Shared leases cover a complete tool call. Lifecycle and snapshot operations drain them first.
func (m *Manager) lock(ctx context.Context, id string, mode int) (*os.File, error) {
	if !wire.ValidID(id) {
		return nil, errors.New("invalid task ID")
	}
	f, err := os.OpenFile(filepath.Join(m.path(id), "lock"), os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	for {
		err = unix.Flock(int(f.Fd()), mode|unix.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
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

func (m *Manager) List() ([]Task, error) {
	list := []Task{}
	entries, err := os.ReadDir(m.tasksDir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() || !wire.ValidID(e.Name()) {
			continue
		}
		t, err := m.load(e.Name())
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, nil
}

func (m *Manager) profile(name string) (snapshot.Profile, error) {
	p, ok := m.profiles[name]
	if !ok {
		return p, fmt.Errorf("unknown storage profile %q", name)
	}
	return p, nil
}

func (m *Manager) Create(ctx context.Context, storage, network string) (string, error) {
	return m.CreateProject(ctx, storage, network, nil)
}

func (m *Manager) CreateProject(ctx context.Context, storage, network string, ref *project.Ref) (string, error) {
	var key [12]byte
	if _, err := rand.Read(key[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(key[:])
	return id, m.initialize(ctx, id, storage, network, ref, false)
}

func (m *Manager) slot(id string) project.Slot {
	return project.Slot(filepath.Join(m.path(id), "view"))
}

func (m *Manager) projectStorage(t Task) (snapshot.Profile, error) {
	if t.Project == nil {
		return snapshot.Profile{}, errors.New("create this session with --workspace to share project files")
	}
	p := snapshot.Profile{Directory: filepath.Dir(m.tasksDir)}
	if t.Storage != "local" {
		var err error
		p, err = m.profile(t.Storage)
		if err != nil {
			return p, err
		}
	}
	return t.Project.Storage(p)
}

func (m *Manager) initialize(ctx context.Context, id, storage, network string, ref *project.Ref, restore bool) (err error) {
	if !wire.ValidID(id) {
		return errors.New("invalid task ID")
	}
	if network != "none" && network != "public" {
		return errors.New("network must be none or public")
	}
	if storage != "local" {
		if _, err = m.profile(storage); err != nil {
			return err
		}
	}
	dir := m.path(id)
	if err = os.Mkdir(dir, 0700); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, snapshot.RemoveTree(dir))
		}
	}()
	for _, name := range []string{"workspace", "home", "tmp"} {
		if err = os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
		return err
	}
	t := Task{ID: id, Storage: storage, Network: network, State: "running", Runtime: m.version, Project: ref}
	var shared snapshot.Profile
	if ref != nil {
		shared, err = m.projectStorage(t)
		if err != nil {
			return err
		}
		if err = shared.CheckConditions(ctx); err != nil {
			return err
		}
		if err = m.slot(id).Adopt(filepath.Join(dir, "workspace")); err != nil {
			return err
		}
	}
	if restore {
		if err = m.pull(ctx, t); err != nil {
			return err
		}
	} else {
		// The base interpreter must come from the release, including ensurepip's offline wheel.
		res, err := m.execute(ctx, dir, "none", wire.Request{Args: []string{m.python(), "-I", "-m", "venv", "--copies", ".venv"}})
		if err != nil {
			return err
		}
		if res.ExitCode != 0 {
			return fmt.Errorf("initialize task Python: %s", res.Stderr)
		}
		if ref != nil {
			if _, err = project.Update(ctx, shared, m.slot(id), wire.Request{Op: wire.ProjectSync}); err != nil {
				return err
			}
		}
	}
	return save(dir, t)
}

func (m *Manager) Call(ctx context.Context, id string, r wire.Request) (wire.Result, error) {
	if err := r.ValidateTool(); err != nil {
		return wire.Result{}, err
	}
	lockMode := unix.LOCK_SH
	if r.IsProject() {
		lockMode = unix.LOCK_EX
	}
	lease, err := m.lock(ctx, id, lockMode)
	if err != nil {
		return wire.Result{}, err
	}
	defer lease.Close()
	t, err := m.Running(id)
	if err != nil {
		return wire.Result{}, err
	}
	if r.Op == "exec" {
		return m.execute(ctx, m.path(id), t.Network, r)
	}
	if r.IsProject() {
		p, err := m.projectStorage(t)
		if err != nil {
			return wire.Result{}, err
		}
		return project.Update(ctx, p, m.slot(id), r)
	}
	root, err := os.OpenRoot(filepath.Join(m.path(id), "workspace"))
	if err != nil {
		return wire.Result{}, err
	}
	defer root.Close()
	if r.Op == "write" {
		return wire.Result{}, wire.WriteFile(root, r.Path, r.Data)
	}
	data, err := wire.ReadFile(root, r.Path)
	return wire.Result{Data: data}, err
}

// A project task backup includes the matching base and the complete private
// environment. Its scope and archive identity must match on cold restore.
func (m *Manager) backup(t Task) (snapshot.Profile, string, string, error) {
	p, err := m.profile(t.Storage)
	identity := t.ID + "/" + t.Runtime
	dir := filepath.Join(m.path(t.ID), "workspace")
	if err == nil && t.Project != nil {
		p, err = t.Project.Storage(p)
		if err == nil {
			p, err = p.Under("sessions")
		}
		dir = string(m.slot(t.ID))
		identity += "/" + t.Project.Key()
	}
	return p, dir, identity, err
}
func (m *Manager) push(ctx context.Context, t Task) error {
	if t.Storage == "local" {
		return nil
	}
	p, source, identity, err := m.backup(t)
	if err != nil {
		return err
	}
	dir := m.path(t.ID)
	f, err := os.CreateTemp(dir, ".upload-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = snapshot.Pack(f, source, identity); err != nil {
		return err
	}
	if _, err = f.Seek(0, 0); err != nil {
		return err
	}
	return p.Upload(ctx, t.ID, f)
}

func (m *Manager) pull(ctx context.Context, t Task) error {
	if t.Storage == "local" {
		return nil
	}
	p, dest, identity, err := m.backup(t)
	if err != nil {
		return err
	}
	r, err := p.Download(ctx, t.ID)
	if err != nil {
		return err
	}
	defer r.Close()
	dir := m.path(t.ID)
	pending, err := os.MkdirTemp(dir, ".restore-")
	if err != nil {
		return err
	}
	defer snapshot.RemoveTree(pending)
	if err = snapshot.Unpack(r, pending, identity); err != nil {
		return err
	}
	if t.Project != nil {
		if _, err = project.Slot(pending).Base(); err != nil {
			return err
		}
	}
	return snapshot.ExchangeDirs(pending, dest)
}

func (m *Manager) Lifecycle(ctx context.Context, op, id, storage string) error {
	return m.lifecycle(ctx, op, id, storage, nil)
}

func (m *Manager) StartProject(ctx context.Context, id, storage string, ref *project.Ref) error {
	return m.lifecycle(ctx, "start", id, storage, ref)
}

func (m *Manager) lifecycle(ctx context.Context, op, id, storage string, ref *project.Ref) error {
	lease, err := m.lock(ctx, id, unix.LOCK_EX)
	if errors.Is(err, os.ErrNotExist) && op == "start" && storage != "" && storage != "local" {
		return m.initialize(ctx, id, storage, "none", ref, true)
	}
	if err != nil {
		return err
	}
	defer lease.Close()
	t, err := m.load(id)
	if err != nil {
		return err
	}
	if storage != "" && storage != t.Storage {
		return errors.New("storage differs from the existing task")
	}
	if ref != nil && (t.Project == nil || *ref != *t.Project) {
		return errors.New("workspace differs from existing task")
	}
	switch op {
	case "start":
		if t.State == "running" {
			return nil
		}
		if t.State != "stopped" {
			return errors.New("sync the pending workspace before starting")
		}
		if err = m.pull(ctx, t); err != nil {
			return err
		}
		t.State = "running"
	case "stop", "sync":
		if t.State == "stopped" {
			return nil
		}
		if op == "stop" {
			t.State = "sync-pending"
			if err = save(m.path(id), t); err != nil {
				return err
			}
		}
		if err = m.push(ctx, t); err != nil {
			return err
		}
		if t.State == "sync-pending" {
			t.State = "stopped"
		}
	case "rm":
		if t.State != "stopped" {
			return errors.New("stop and sync the task before removing it")
		}
		return snapshot.RemoveTree(m.path(id))
	default:
		return fmt.Errorf("unknown task operation %s", op)
	}
	return save(m.path(id), t)
}

func (m *Manager) Doctor(ctx context.Context) error {
	for _, name := range []string{"env", "ls", "cat", "sh", "bash", "python3", "node", "npm", "git", "curl"} {
		st, err := os.Stat(filepath.Join(m.toolBin(), name))
		if err != nil {
			return fmt.Errorf("incomplete runtime: %w", err)
		}
		if !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
			return fmt.Errorf("runtime tool %s is not executable", name)
		}
	}
	dir, err := os.MkdirTemp(m.tasksDir, ".doctor-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, name := range []string{"home", "workspace", "tmp"} {
		if err = os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			return err
		}
	}
	marker := filepath.Join(dir, "private-marker")
	if err = os.WriteFile(marker, []byte("manager only"), 0600); err != nil {
		return err
	}
	res, err := m.execute(ctx, dir, "none", wire.Request{Args: []string{"sh", "-c", `printf ok > proof && cat proof && ! cat "$1" 2>/dev/null`, "doctor", marker}, Timeout: 10})
	if err != nil {
		return err
	}
	if res.ExitCode != 0 || res.Stdout != "ok" {
		return fmt.Errorf("task isolation check failed (exit %d): %s", res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	return nil
}
