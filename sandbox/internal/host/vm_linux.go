package host

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/egress"
	"github.com/hejw/likedocker/sandbox/internal/project"
	"github.com/hejw/likedocker/sandbox/internal/snapshot"
	"github.com/hejw/likedocker/sandbox/internal/wire"
	"golang.org/x/sys/unix"
)

// The jail contains the VMM executable and /dev/kvm. /run on many Linux
// systems is mounted noexec,nodev; keep only operator sockets under /run.
const jailBase = "/var/lib/likedocker-sandbox/jails"
const vmmUID = 51001

func KVM() error {
	f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	version, _, e := unix.Syscall(unix.SYS_IOCTL, f.Fd(), 0xae00, 0)
	if e != 0 {
		return e
	}
	if version != 12 {
		return fmt.Errorf("unsupported KVM API %d", version)
	}
	return nil
}

type tail struct {
	mu   sync.Mutex
	data []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.data = append(t.data, p...)
	if len(t.data) > 8192 {
		t.data = append([]byte{}, t.data[len(t.data)-8192:]...)
	}
	return len(p), nil
}
func (t *tail) String() string { t.mu.Lock(); defer t.mu.Unlock(); return string(t.data) }

type machine struct {
	jail    string
	mounted []string
	proxy   *http.Server
	guest   *wire.Client
	cmd     *exec.Cmd
	done    chan struct{}
	waitErr error
	logs    tail
}

func newMachine(id string) *machine {
	return &machine{jail: filepath.Join(jailBase, "firecracker", id, "root"), done: make(chan struct{})}
}
func (m *machine) bind(source, name string, readonly bool) error {
	dest := filepath.Join(m.jail, name)
	f, e := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	f.Close()
	if e = unix.Mount(source, dest, "", unix.MS_BIND, ""); e != nil {
		return e
	}
	m.mounted = append(m.mounted, dest)
	if readonly {
		return unix.Mount("", dest, "", unix.MS_REMOUNT|unix.MS_BIND|unix.MS_RDONLY, "")
	}
	return nil
}
func (m *machine) close() error {
	if m.proxy != nil {
		m.proxy.Close()
	}
	var err error
	for i := len(m.mounted) - 1; i >= 0; i-- {
		err = errors.Join(err, unix.Unmount(m.mounted[i], 0))
	}
	if err != nil {
		return err
	}
	return os.RemoveAll(filepath.Dir(m.jail))
}
func guestDial(path string) wire.Dial {
	return func(ctx context.Context) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
		if err != nil {
			return nil, err
		}
		c.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err = fmt.Fprintf(c, "CONNECT %d\n", wire.AgentPort); err == nil {
			var line string
			line, err = bufio.NewReader(io.LimitReader(c, 80)).ReadString('\n')
			if err == nil && !strings.HasPrefix(line, "OK ") {
				err = errors.New("guest port unavailable")
			}
		}
		if err != nil {
			c.Close()
			return nil, err
		}
		c.SetDeadline(time.Time{})
		return c, nil
	}
}
func (m *machine) prepare(c Config, s *Store, t Task) error {
	if t.Arch != runtime.GOARCH {
		return fmt.Errorf("task requires architecture %s", t.Arch)
	}
	hash, e := digest(c.Kernel)
	if e != nil {
		return e
	}
	if hash != t.KernelSHA {
		return errors.New("guest kernel digest differs from task manifest")
	}
	if e = os.MkdirAll(filepath.Dir(m.jail), 0700); e != nil {
		return e
	}
	if e = os.Mkdir(m.jail, 0755); e != nil {
		return e
	}
	if e = m.bind(c.Kernel, "kernel", true); e != nil {
		return e
	}
	if e = m.bind(filepath.Join(s.task(t.ID), "root.ext4"), "root.ext4", false); e != nil {
		return e
	}
	config := map[string]any{
		"boot-source":    map[string]any{"kernel_image_path": "/kernel", "boot_args": "console=ttyS0 reboot=k panic=1 pci=off quiet random.trust_cpu=on"},
		"machine-config": map[string]any{"vcpu_count": t.CPUs, "mem_size_mib": t.Memory},
		"drives":         []map[string]any{{"drive_id": "rootfs", "path_on_host": "/root.ext4", "is_root_device": true, "is_read_only": false, "cache_type": "Writeback"}},
		"vsock":          map[string]any{"guest_cid": 3, "uds_path": "/v.sock"},
	}
	data, e := json.Marshal(config)
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(m.jail, "vm.json"), data, 0644); e != nil {
		return e
	}
	if e = os.Chown(m.jail, vmmUID, vmmUID); e != nil {
		return e
	}
	sock := filepath.Join(m.jail, "v.sock")
	m.guest = wire.NewClient(guestDial(sock))
	l, e := wire.PrivateListener(fmt.Sprintf("%s_%d", sock, wire.ProxyPort), vmmUID)
	if e != nil {
		return e
	}
	policy := egress.Policy{Deny: c.Deny}
	for _, profile := range c.Profiles {
		policy.Protected = append(policy.Protected, profile.ProtectedHosts...)
		if p := profile.WorkspaceStorage; p != nil && p.Endpoint != "" {
			u, _ := url.Parse(p.Endpoint) // LoadConfig validates the endpoint.
			policy.Protected = append(policy.Protected, u.Hostname())
		}
	}
	m.proxy = &http.Server{Handler: policy, ReadHeaderTimeout: 8 * time.Second, MaxHeaderBytes: 32768}
	go m.proxy.Serve(l)
	return nil
}
func (m *machine) launch(id string) error {
	cmd := exec.Command("/usr/local/bin/jailer",
		"--id", id, "--exec-file", "/usr/local/bin/firecracker",
		"--uid", strconv.Itoa(vmmUID), "--gid", strconv.Itoa(vmmUID),
		"--chroot-base-dir", jailBase, "--cgroup-version", "2",
		"--", "--no-api", "--config-file", "/vm.json")
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	cmd.Stdout = &m.logs
	cmd.Stderr = &m.logs
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if e := cmd.Start(); e != nil {
		return e
	}
	m.cmd = cmd
	go func() { m.waitErr = cmd.Wait(); close(m.done) }()
	return nil
}
func (m *machine) boot() error {
	timeout := time.NewTimer(120 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-m.done:
			return fmt.Errorf("VM exited during boot (%v): %s", m.waitErr, m.logs.String())
		case <-timeout.C:
			return fmt.Errorf("guest readiness timed out: %s", m.logs.String())
		case <-time.After(200 * time.Millisecond):
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			res, e := m.guest.Call(ctx, wire.Request{Op: "health"})
			cancel()
			if e == nil && res.Stdout == "ready" {
				return nil
			}
		}
	}
}
func (m *machine) stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, e := m.guest.Call(ctx, wire.Request{Op: "shutdown"}); e != nil {
		return fmt.Errorf("guest flush/shutdown: %w", e)
	}
	select {
	case <-m.done:
		return m.waitErr
	case <-ctx.Done():
		return errors.New("guest shutdown timed out")
	}
}
func (m *machine) kill() {
	if m.cmd != nil {
		select {
		case <-m.done:
		default:
			_ = m.cmd.Process.Kill()
			<-m.done
		}
	}
}
func launchSupervisor(profile, id string, uid int) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	r, w, e := os.Pipe()
	if e != nil {
		return e
	}
	defer r.Close()
	cmd := exec.Command(exe, "_supervise", profile, id, strconv.Itoa(uid))
	cmd.ExtraFiles = []*os.File{w}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if e = cmd.Start(); e != nil {
		w.Close()
		return e
	}
	w.Close()
	go cmd.Wait()
	var reply string
	if e = json.NewDecoder(r).Decode(&reply); e != nil {
		return fmt.Errorf("supervisor startup: %w", e)
	}
	if reply != "" {
		return errors.New(reply)
	}
	return nil
}
func (c Config) Start(id string) error {
	s, t, e := c.Find(id)
	if e != nil {
		return e
	}
	s.Close()
	if t.ClusterManaged {
		return launchSupervisor(t.Storage, id, 0)
	}
	uid, e := OperatorUID()
	if e != nil {
		return e
	}
	return launchSupervisor(t.Storage, id, uid)
}
func (c Config) Supervise(profile, id string, uid int, ready *os.File) (err error) {
	notified := false
	notify := func(msg string) {
		if !notified {
			_ = json.NewEncoder(ready).Encode(msg)
			_ = ready.Close()
			notified = true
		}
	}
	defer func() {
		if err != nil {
			notify(err.Error())
		}
	}()
	if !wire.ValidID(id) || uid < 0 {
		return errors.New("invalid supervisor arguments")
	}
	if err = KVM(); err != nil {
		return err
	}
	s, err := c.Open(profile)
	if err != nil {
		return err
	}
	defer s.Close()
	t, lock, err := s.claim(id)
	if err != nil {
		return err
	}
	defer lock.Close()
	if t.Storage != profile {
		return errors.New("storage profile mismatch")
	}
	if t.ClusterManaged && uid != 0 {
		return errors.New("cluster tools require the worker identity")
	}
	if t.Project != nil && uid != t.Operator {
		return errors.New("workspace session belongs to a different host operator")
	}
	if err = os.MkdirAll(jailBase, 0700); err != nil {
		return err
	}
	if err = os.MkdirAll(wire.RunDir, 0711); err != nil {
		return err
	}
	local := filepath.Join(wire.RunDir, id)
	if err = os.Mkdir(local, 0711); err != nil {
		return fmt.Errorf("create local task directory: %w", err)
	}
	var reply chan error
	var admin *http.Server
	var ctrl net.Listener
	defer func() {
		if ctrl != nil {
			_ = ctrl.Close()
		}
		err = errors.Join(err, os.RemoveAll(local))
		lock.Close()
		if reply != nil {
			reply <- err
		}
		if admin != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = admin.Shutdown(ctx)
		}
	}()
	disk, err := os.OpenFile(filepath.Join(s.task(id), "root.ext4"), os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer disk.Close()
	m := newMachine(id)
	// Never remove a pre-existing jail, which can contain live mount points.
	if _, e := os.Lstat(filepath.Dir(m.jail)); !os.IsNotExist(e) {
		return errors.New("existing or inaccessible task jail")
	}
	if err = m.prepare(c, s, t); err != nil {
		return errors.Join(err, m.close())
	}
	host, err := os.Hostname()
	if err != nil {
		return errors.Join(err, m.close())
	}
	t.Host = host
	t.State = "starting"
	if err = save(s.task(id), t); err != nil {
		return errors.Join(err, m.close())
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread() // parent of the jailer's Pdeathsig
	// Complete all disk I/O and record the state under the writer lock. An
	// unclean exit deliberately leaves a durable owner even after flock drops.
	defer func() {
		m.kill()
		err = s.finish(t, disk, errors.Join(err, m.close()))
	}()
	if err = m.launch(id); err != nil {
		return err
	}
	if err = m.boot(); err != nil {
		return err
	}
	var projects snapshot.Profile
	var calls sync.RWMutex
	if t.Project != nil {
		storage := snapshot.Profile{Directory: s.path}
		if configured := c.Profiles[profile].WorkspaceStorage; configured != nil {
			storage = *configured
		}
		projects, err = t.Project.Storage(storage)
		if err != nil {
			return err
		}
		ctx := context.Background()
		if err = projects.CheckConditions(ctx); err != nil {
			return err
		}
		state, e := m.guest.Call(ctx, wire.Request{Op: "project_prepare"})
		if e != nil {
			return fmt.Errorf("prepare workspace (requires a project-capable guest template): %w", e)
		}
		if state.Stdout == "new" {
			if _, err = project.Update(ctx, projects, m.guest, wire.Request{Op: wire.ProjectSync}); err != nil {
				return err
			}
		}
	}
	toolPath, _ := wire.ToolsSocket(id)
	l, err := wire.PrivateListener(toolPath, uid)
	if err != nil {
		return err
	}
	serv := wire.Serve(l, func(ctx context.Context, r wire.Request) (wire.Result, error) {
		if r.Op == "project_enabled" {
			return wire.Result{Stdout: strconv.FormatBool(t.Project != nil)}, nil
		}
		if e := r.ValidateTool(); e != nil {
			return wire.Result{}, e
		}
		if r.IsProject() {
			if t.Project == nil {
				return wire.Result{}, errors.New("create this task with --workspace")
			}
			calls.Lock()
			defer calls.Unlock()
			return project.Update(ctx, projects, m.guest, r)
		}
		if t.ClusterManaged {
			calls.Lock()
			defer calls.Unlock()
		} else if t.Project != nil {
			calls.RLock()
			defer calls.RUnlock()
		}
		return m.guest.Call(ctx, r)
	})
	defer serv.Close()
	ctrl, err = wire.PrivateListener(filepath.Join(local, "control.sock"), 0)
	if err != nil {
		return err
	}
	stops := make(chan chan error)
	closing := make(chan struct{})
	defer close(closing)
	admin = wire.Serve(ctrl, func(ctx context.Context, r wire.Request) (wire.Result, error) {
		if r.Op != "stop" {
			return wire.Result{}, errors.New("expected stop")
		}
		response := make(chan error, 1)
		select {
		case stops <- response:
		case <-closing:
			return wire.Result{}, errors.New("task already stopping")
		case <-ctx.Done():
			return wire.Result{}, ctx.Err()
		}
		return wire.Result{}, <-response
	})
	t.State = "running"
	if err = save(s.task(id), t); err != nil {
		return err
	}
	notify("")
	select {
	case reply = <-stops:
		if t.Project != nil || t.ClusterManaged {
			_ = serv.Shutdown(context.Background())
		} else {
			_ = serv.Close()
		}
		return m.stop()
	case <-m.done:
		return fmt.Errorf("VM exited without a clean stop (%v): %s", m.waitErr, m.logs.String())
	}
}
func Stop(id string) error {
	if !wire.ValidID(id) {
		return errors.New("invalid task ID")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, e := wire.Local(filepath.Join(wire.RunDir, id, "control.sock")).Call(ctx, wire.Request{Op: "stop"})
	return e
}
