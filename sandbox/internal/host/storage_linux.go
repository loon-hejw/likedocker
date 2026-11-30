// Package host owns VM lifecycle and remote disks on a trusted Linux node.
package host

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/project"
	"github.com/hejw/likedocker/sandbox/internal/snapshot"
	"github.com/hejw/likedocker/sandbox/internal/wire"
	"golang.org/x/sys/unix"
)

const ConfigPath = "/etc/likedocker-sandbox/config.json"

type Profile struct {
	WorkspaceStorage *snapshot.Profile `json:"workspace_storage,omitempty"`
	Kind             string            `json:"kind"`
	Mount            string            `json:"mount"`
	ProtectedHosts   []string          `json:"protected_hosts"`
}
type Config struct {
	Kernel          string             `json:"kernel"`
	Template        string             `json:"template"`
	TemplateVersion string             `json:"template_version"`
	HostTools       string             `json:"host_tools,omitempty"`
	Profiles        map[string]Profile `json:"profiles"`
	Deny            []netip.Prefix     `json:"deny_cidrs"`
}

func LoadConfig() (Config, error) {
	var c Config
	b, err := os.ReadFile(ConfigPath)
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if !filepath.IsAbs(c.Kernel) || !filepath.IsAbs(c.Template) || c.TemplateVersion == "" || len(c.Profiles) == 0 {
		return c, errors.New("incomplete sandbox configuration")
	}
	if c.HostTools != "" && !filepath.IsAbs(c.HostTools) {
		return c, errors.New("host_tools must be an absolute path")
	}
	for name, p := range c.Profiles {
		if p.WorkspaceStorage != nil {
			if err := p.WorkspaceStorage.Validate(); err != nil {
				return c, fmt.Errorf("workspace storage %s: %w", name, err)
			}
		}
		if name == "" || !filepath.IsAbs(p.Mount) || filepath.Clean(p.Mount) != p.Mount || (p.Kind != "nfs" && p.Kind != "s3") {
			return c, fmt.Errorf("invalid storage profile %q", name)
		}
		if len(p.ProtectedHosts) == 0 {
			return c, fmt.Errorf("storage profile %q requires its protected service hosts", name)
		}
	}
	return c, nil
}

type Task struct {
	ClusterManaged  bool         `json:"cluster_managed,omitempty"`
	Project         *project.Ref `json:"project,omitempty"`
	Operator        int          `json:"project_operator_uid,omitempty"`
	ID              string       `json:"id"`
	Storage         string       `json:"storage"`
	Arch            string       `json:"arch"`
	TemplateVersion string       `json:"template_version"`
	KernelSHA       string       `json:"kernel_sha256"`
	CPUs            int          `json:"cpus"`
	Memory          int          `json:"memory_mib"`
	Disk            int          `json:"disk_gib"`
	State           string       `json:"state"`
	Host            string       `json:"host,omitempty"`
	Failure         string       `json:"failure,omitempty"`
	Created         time.Time    `json:"created"`
}
type Store struct {
	dir  *os.File
	path string
}

func (s *Store) Close()                { s.dir.Close() }
func (s *Store) task(id string) string { return filepath.Join(s.path, id) }
func ConfiguredMount(info, id, mount, kind string) error {
	escape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\")
	for line := range strings.SplitSeq(info, "\n") {
		a, b, ok := strings.Cut(line, " - ")
		f, fs := strings.Fields(a), strings.Fields(b)
		if !ok || len(f) < 6 || len(fs) < 3 || f[0] != id || escape.Replace(f[4]) != mount {
			continue
		}
		opts := strings.Split(f[5]+","+fs[2], ",")
		if !slices.Contains(opts, "rw") || slices.Contains(opts, "ro") {
			return errors.New("storage is read-only")
		}
		if kind == "nfs" && (fs[0] == "nfs4" || (fs[0] == "nfs" && strings.Contains(fs[2], "vers=4"))) {
			for _, v := range opts {
				if v == "nolock" || v == "local_lock=all" || v == "local_lock=flock" {
					return errors.New("NFS requires distributed flock")
				}
			}
			return nil
		}
		if kind == "s3" && fs[0] == "fuse.juicefs" {
			return nil
		}
	}
	return fmt.Errorf("%s is not a mounted %s backend", mount, kind)
}
func (c Config) Open(name string) (*Store, error) {
	p, ok := c.Profiles[name]
	if !ok {
		return nil, fmt.Errorf("unknown storage profile %q", name)
	}
	f, err := os.Open(p.Mount)
	if err != nil {
		return nil, err
	}
	closeErr := func(err error) (*Store, error) { f.Close(); return nil, err }
	fdinfo, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", f.Fd()))
	if err != nil {
		return closeErr(err)
	}
	var mountID string
	for line := range strings.SplitSeq(string(fdinfo), "\n") {
		if v, ok := strings.CutPrefix(line, "mnt_id:"); ok {
			mountID = strings.TrimSpace(v)
		}
	}
	info, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return closeErr(err)
	}
	if err = ConfiguredMount(string(info), mountID, p.Mount, p.Kind); err != nil {
		return closeErr(err)
	}
	// Pin the verified mount while helpers and the supervisor access it. Using
	// /proc/<pid> also lets trusted child utilities open it after exec.
	store := &Store{f, fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), f.Fd())}
	if p.Kind == "s3" {
		cfg, err := os.Open(filepath.Join(store.path, ".config"))
		if err != nil {
			return closeErr(err)
		}
		defer cfg.Close()
		var effective struct {
			Format struct{ Storage string }
			Chunk  struct{ Writeback *bool }
		}
		if err = json.NewDecoder(io.LimitReader(cfg, 1<<20)).Decode(&effective); err != nil {
			return closeErr(fmt.Errorf("read effective JuiceFS settings: %w", err))
		}
		if (effective.Format.Storage != "s3" && effective.Format.Storage != "minio") || effective.Chunk.Writeback == nil || *effective.Chunk.Writeback {
			return closeErr(errors.New("expected S3-backed JuiceFS with client writeback disabled"))
		}
	}
	return store, nil
}
func (s *Store) load(id string) (Task, error) {
	var t Task
	if !wire.ValidID(id) {
		return t, errors.New("invalid task ID")
	}
	b, err := os.ReadFile(filepath.Join(s.task(id), "task.json"))
	if err != nil {
		return t, err
	}
	if err = json.Unmarshal(b, &t); err != nil {
		return t, err
	}
	if t.ID != id {
		return t, errors.New("invalid task manifest")
	}
	return t, nil
}
func syncPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func save(dir string, t Task) error {
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".manifest-")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	e := f.Close()
	if err != nil {
		return err
	}
	if e != nil {
		return e
	}
	if err = os.Rename(name, filepath.Join(dir, "task.json")); err != nil {
		return err
	}
	return syncPath(dir)
}
func digest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func (c Config) runTool(name string, args ...string) error {
	program := name
	if c.HostTools != "" {
		program = filepath.Join(c.HostTools, "ld.so")
		args = append([]string{"--inhibit-cache", "--library-path", filepath.Join(c.HostTools, "lib"), filepath.Join(c.HostTools, name)}, args...)
	}
	if b, e := exec.Command(program, args...).CombinedOutput(); e != nil {
		return fmt.Errorf("%s: %w: %s", name, e, strings.TrimSpace(string(b)))
	}
	return nil
}
func (c Config) Create(profile string, cpus, mem, disk int) (Task, error) {
	return c.CreateProject(profile, cpus, mem, disk, nil)
}
func (c Config) CreateProject(profile string, cpus, mem, disk int, ref *project.Ref) (Task, error) {
	var id [12]byte
	if _, err := rand.Read(id[:]); err != nil {
		return Task{}, err
	}
	return c.createDisk(hex.EncodeToString(id[:]), profile, cpus, mem, disk, ref, false)
}

// CreateAssigned uses the ID already reserved by the control service.
func (c Config) CreateAssigned(id, profile string, cpus, mem, disk int, ref *project.Ref) (Task, error) {
	if !wire.ValidID(id) {
		return Task{}, errors.New("invalid assigned ID")
	}
	return c.createDisk(id, profile, cpus, mem, disk, ref, true)
}

// Inspect distinguishes a missing disk from an inaccessible mount or damaged manifest.
func (c Config) Inspect(profile, id string) (*Task, error) {
	if !wire.ValidID(id) {
		return nil, errors.New("invalid task ID")
	}
	s, err := c.Open(profile)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if _, err = os.Stat(s.task(id)); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	t, err := s.load(id)
	return &t, err
}

func (c Config) KernelDigest() (string, error) { return digest(c.Kernel) }

func (c Config) createDisk(id, profile string, cpus, mem, disk int, ref *project.Ref, managed bool) (Task, error) {
	var t Task
	if cpus < 1 || cpus > 32 || mem < 256 || mem > 131072 || disk < 1 || disk > 1024 {
		return t, errors.New("invalid VM quota (CPU 1..32, memory 256..131072 MiB, disk 1..1024 GiB)")
	}
	s, err := c.Open(profile)
	if err != nil {
		return t, err
	}
	defer s.Close()
	info, err := os.Stat(c.Template)
	if err != nil {
		return t, err
	}
	if !info.Mode().IsRegular() || info.Size() > int64(disk)<<30 {
		return t, errors.New("template does not fit in the requested disk")
	}
	hash, err := digest(c.Kernel)
	if err != nil {
		return t, err
	}
	t = Task{
		ID: id, ClusterManaged: managed, Storage: profile, Arch: runtime.GOARCH,
		TemplateVersion: c.TemplateVersion, KernelSHA: hash,
		CPUs: cpus, Memory: mem, Disk: disk, State: "stopped", Created: time.Now().UTC(),
	}
	if ref != nil {
		t.Project = ref
		if !managed {
			t.Operator, err = OperatorUID()
			if err != nil {
				return t, err
			}
		}
	}
	tmp, err := os.MkdirTemp(s.path, ".creating-")
	if err != nil {
		return t, err
	}
	defer os.RemoveAll(tmp)
	dest := filepath.Join(tmp, "root.ext4")
	if err = c.runTool("cp", "--sparse=always", "--reflink=auto", "--", c.Template, dest); err != nil {
		return t, err
	}
	// Share only the disk inode with the reserved VMM group. Root-squashed
	// exports can provide this GID through anongid or a setgid directory.
	info, err = os.Stat(dest)
	if err != nil {
		return t, err
	}
	if info.Sys().(*syscall.Stat_t).Gid != vmmUID {
		if err = os.Chown(dest, -1, vmmUID); err != nil {
			return t, fmt.Errorf("grant disk access to VMM group %d: %w", vmmUID, err)
		}
	}
	if err = os.Chmod(dest, 0660); err != nil {
		return t, err
	}
	if err = os.Truncate(dest, int64(disk)<<30); err != nil {
		return t, err
	}
	// resize2fs only sees a fresh copy of the operator's trusted template.
	if err = c.runTool("resize2fs", "-f", dest); err != nil {
		return t, err
	}
	if err = syncPath(dest); err != nil {
		return t, err
	}
	if err = os.WriteFile(filepath.Join(tmp, "writer.lock"), nil, 0600); err != nil {
		return t, err
	}
	if err = save(tmp, t); err != nil {
		return t, err
	}
	if err = os.Rename(tmp, s.task(t.ID)); err != nil {
		return t, err
	}
	return t, s.dir.Sync()
}
func (c Config) Find(id string) (*Store, Task, error) {
	if !wire.ValidID(id) {
		return nil, Task{}, errors.New("invalid task ID")
	}
	var failures []error
	for p := range c.Profiles {
		s, e := c.Open(p)
		if e != nil {
			failures = append(failures, e)
			continue
		}
		t, e := s.load(id)
		if e == nil && t.Storage == p {
			return s, t, nil
		}
		s.Close()
		if e != nil && !os.IsNotExist(e) {
			failures = append(failures, e)
		}
	}
	return nil, Task{}, errors.Join(append([]error{fmt.Errorf("task %s not found", id)}, failures...)...)
}
func (c Config) List() ([]Task, error) {
	out := []Task{}
	for p := range c.Profiles {
		s, e := c.Open(p)
		if e != nil {
			return nil, e
		}
		entries, e := os.ReadDir(s.path)
		if e != nil {
			s.Close()
			return nil, e
		}
		for _, de := range entries {
			if !wire.ValidID(de.Name()) {
				continue
			}
			t, e := s.load(de.Name())
			if e != nil {
				s.Close()
				return nil, e
			}
			out = append(out, t)
		}
		s.Close()
	}
	slices.SortFunc(out, func(a, b Task) int { return a.Created.Compare(b.Created) })
	return out, nil
}
func (s *Store) claim(id string) (Task, *os.File, error) {
	var t Task
	f, e := os.OpenFile(filepath.Join(s.task(id), "writer.lock"), os.O_RDWR, 0)
	if e != nil {
		return t, nil, e
	}
	if e = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		f.Close()
		return t, nil, fmt.Errorf("cannot acquire remote writer lock: %w", e)
	}
	t, e = s.load(id)
	if e == nil && t.State != "stopped" {
		e = fmt.Errorf("task is %s on %s: %s", t.State, t.Host, t.Failure)
	}
	if e != nil {
		f.Close()
		return t, nil, e
	}
	return t, f, nil
}

// The backing FD is opened before boot so fsync can report writeback errors
// from this VM's lifetime, even if another client opens the path later.
func (s *Store) finish(t Task, disk *os.File, outcome error) error {
	if outcome == nil {
		outcome = disk.Sync()
	}
	if outcome == nil {
		backing, err := disk.Stat()
		current, pathErr := os.Stat(filepath.Join(s.task(t.ID), "root.ext4"))
		outcome = errors.Join(err, pathErr)
		if outcome == nil && !os.SameFile(backing, current) {
			outcome = errors.New("backing disk changed during execution")
		}
	}
	if outcome != nil {
		t.State, t.Failure = "faulted", outcome.Error()
	} else {
		t.State, t.Host, t.Failure = "stopped", "", ""
	}
	return errors.Join(outcome, save(s.task(t.ID), t))
}
func (c Config) Remove(id string) error {
	s, _, e := c.Find(id)
	if e != nil {
		return e
	}
	defer s.Close()
	_, lock, e := s.claim(id)
	if e != nil {
		return e
	}
	retired := filepath.Join(s.path, ".removed-"+id)
	if e = os.Rename(s.task(id), retired); e != nil {
		lock.Close()
		return e
	}
	// The task name is gone. Release the lock before unlinking its inode on NFS.
	if e = lock.Close(); e != nil {
		return e
	}
	if e = os.RemoveAll(retired); e != nil {
		return e
	}
	return s.dir.Sync()
}

// FinishRemoval resumes cleanup after a worker renamed the task and lost its reply.
// The active task path is never removed here.
func (c Config) FinishRemoval(profile, id string) error {
	if !wire.ValidID(id) {
		return errors.New("invalid task ID")
	}
	s, err := c.Open(profile)
	if err != nil {
		return err
	}
	defer s.Close()
	if err = os.RemoveAll(filepath.Join(s.path, ".removed-"+id)); err != nil {
		return err
	}
	return s.dir.Sync()
}
func OperatorUID() (int, error) {
	s := os.Getenv("SUDO_UID")
	if s == "" {
		return 0, nil
	}
	uid, e := strconv.Atoi(s)
	if e != nil || uid < 0 {
		return 0, errors.New("invalid operator UID")
	}
	return uid, nil
}
