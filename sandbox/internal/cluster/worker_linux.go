package cluster

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/host"
	"github.com/hejw/likedocker/sandbox/internal/project"
	"github.com/hejw/likedocker/sandbox/internal/wire"
	"golang.org/x/sys/unix"
)

type worker struct {
	cfg              WorkerConfig
	host             host.Config
	kernel, hostname string
	locks            gates
	starts           chan struct{}
}

func RunWorker(ctx context.Context, cfg WorkerConfig) error {
	if os.Geteuid() != 0 {
		return errors.New("worker requires root on a Linux/KVM node")
	}
	if cfg.ID == "" || strings.ContainsAny(cfg.ID, "/*:") || cfg.ID == controllerName || !endpoint(cfg.Server) || cfg.Listen == "" ||
		cfg.CPUs <= 0 || cfg.Memory <= 0 || cfg.StartSlots <= 0 {
		return errors.New("invalid worker identity, endpoint or capacity")
	}
	if err := host.KVM(); err != nil {
		return err
	}
	if _, err := os.Stat("/sys/fs/cgroup/cgroup.controllers"); err != nil {
		return fmt.Errorf("cgroup v2: %w", err)
	}
	h, err := host.LoadConfig()
	if err != nil {
		return err
	}
	kernel, err := h.KernelDigest()
	if err != nil {
		return err
	}
	name, err := os.Hostname()
	if err != nil {
		return err
	}
	w := &worker{cfg: cfg, host: h, kernel: kernel, hostname: name, starts: make(chan struct{}, cfg.StartSlots)}
	t, err := cfg.TLS.config()
	if err != nil {
		return err
	}
	t.ClientAuth = tls.RequireAndVerifyClientCert
	uplink := client(t, controllerName)
	defer uplink.CloseIdleConnections()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		tick := time.NewTicker(heartbeatEvery)
		defer tick.Stop()
		for ctx.Err() == nil {
			report, e := w.report()
			if e == nil {
				c, stop := context.WithTimeout(ctx, heartbeatEvery)
				e = post(c, uplink, cfg.Server+"/internal/nodes/"+cfg.ID, report, nil)
				stop()
			}
			if e != nil && ctx.Err() == nil {
				log.Printf("worker heartbeat: %v", e)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /internal/command", func(rw http.ResponseWriter, r *http.Request) {
		if !peer(r, controllerName) {
			http.Error(rw, "controller certificate required", 403)
			return
		}
		var c command
		if err := decode(http.MaxBytesReader(rw, r.Body, wire.MaxMessage), &c); err != nil || !wire.ValidID(c.Task.ID) || c.Task.Node != cfg.ID {
			http.Error(rw, "invalid assignment", 400)
			return
		}
		release, ok := w.locks.enter(r.Context(), c.Task.ID, true)
		if !ok {
			return
		}
		defer release()
		out := w.apply(r.Context(), c)
		jsonReply(rw, 200, out)
	})
	return serve(ctx, cfg.Listen, t, mux)
}
func (w *worker) report() (Report, error) {
	var sys unix.Sysinfo_t
	if err := unix.Sysinfo(&sys); err != nil {
		return Report{}, err
	}
	r := Report{Runtime: "firecracker", Arch: runtime.GOARCH, Kernel: w.kernel, Template: w.host.TemplateVersion,
		CPUs: min(w.cfg.CPUs, runtime.NumCPU()), Memory: min(w.cfg.Memory, int(sys.Totalram*uint64(sys.Unit)>>20)), StartSlots: w.cfg.StartSlots, Live: []string{}, Profiles: []string{}}
	mem, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return r, err
	}
	for line := range strings.SplitSeq(string(mem), "\n") {
		if strings.HasPrefix(line, "MemAvailable:") {
			var kib int
			fmt.Sscanf(line, "MemAvailable: %d", &kib)
			r.AvailableMemory = kib / 1024
			break
		}
	}
	for name := range w.host.Profiles {
		mount, err := w.host.Open(name)
		if err != nil {
			continue
		}
		mount.Close()
		r.Profiles = append(r.Profiles, name)
	}
	slices.Sort(r.Profiles)
	dirs, err := os.ReadDir(wire.RunDir)
	if os.IsNotExist(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	for _, d := range dirs {
		id := d.Name()
		if !wire.ValidID(id) {
			continue
		}
		s, t, err := w.host.Find(id)
		if err != nil {
			continue
		}
		s.Close()
		if t.Host != w.hostname {
			continue
		}
		if !t.ClusterManaged {
			r.CPUs = max(0, r.CPUs-t.CPUs)
			r.Memory = max(0, r.Memory-t.Memory)
			continue
		}
		if t.State == "running" && socketReady(id) {
			r.Live = append(r.Live, id)
		}
	}
	return r, nil
}

func socketReady(id string) bool {
	path, err := wire.ToolsSocket(id)
	if err != nil {
		return false
	}
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}
func (w *worker) inspect(t Task) (string, error) {
	m, err := w.host.Inspect(t.Spec.Storage, t.ID)
	if err != nil {
		return "unknown", err
	}
	if m == nil {
		return "absent", nil
	}
	if !m.ClusterManaged || m.Arch != t.Arch || m.KernelSHA != t.Kernel || m.TemplateVersion != t.Template || m.Storage != t.Spec.Storage ||
		m.CPUs != t.Spec.CPUs || m.Memory != t.Spec.Memory || m.Disk != t.Spec.Disk {
		return "unknown", errors.New("disk manifest differs from assignment")
	}
	if t.Spec.Workspace != "" {
		ref := project.Ref{Tenant: t.Tenant, Owner: t.Owner, Name: t.Spec.Workspace}
		if m.Project == nil || *m.Project != ref {
			return "unknown", errors.New("workspace binding differs from assignment")
		}
	} else if m.Project != nil {
		return "unknown", errors.New("unexpected workspace binding")
	}
	if m.State == "running" || m.State == "starting" {
		if m.Host != w.hostname {
			return "unknown", errors.New("disk has another writer")
		}
		if m.State == "running" && !socketReady(t.ID) {
			return "unknown", errors.New("writer has not confirmed shutdown")
		}
	}
	return m.State, nil
}
func (w *worker) apply(ctx context.Context, c command) observation {
	t := c.Task
	state, err := w.inspect(t)
	out := observation{State: state}
	if err != nil {
		out.Error = err.Error()
		return out
	}
	switch c.Op {
	case "status":
		return out
	case "start":
		if state == "running" {
			return out
		}
		if state != "stopped" && (state != "absent" || t.Provisioned) {
			out.Error = "cannot start disk in state " + state
			return out
		}
		if w.kernel != t.Kernel || runtime.GOARCH != t.Arch || w.host.TemplateVersion != t.Template {
			out.Error = "incompatible worker"
			return out
		}
		select {
		case w.starts <- struct{}{}:
			defer func() { <-w.starts }()
		case <-ctx.Done():
			out.Error = ctx.Err().Error()
			return out
		}
		if state == "absent" {
			var ref *project.Ref
			if t.Spec.Workspace != "" {
				ref = &project.Ref{Tenant: t.Tenant, Owner: t.Owner, Name: t.Spec.Workspace}
			}
			begin := time.Now()
			_, err = w.host.CreateAssigned(t.ID, t.Spec.Storage, t.Spec.CPUs, t.Spec.Memory, t.Spec.Disk, ref)
			out.DiskMS = time.Since(begin).Milliseconds()
		}
		if err == nil {
			begin := time.Now()
			err = w.host.Start(t.ID)
			out.BootMS = time.Since(begin).Milliseconds()
		}
	case "stop":
		if state == "stopped" {
			return out
		}
		if state == "running" {
			err = host.Stop(t.ID)
		} else {
			err = fmt.Errorf("cannot stop disk in state %s", state)
		}
	case "remove":
		if state == "absent" {
			if err := w.host.FinishRemoval(t.Spec.Storage, t.ID); err != nil {
				out.Error = err.Error()
			}
			return out
		}
		if state == "stopped" {
			err = w.host.Remove(t.ID)
		} else {
			err = fmt.Errorf("cannot remove disk in state %s", state)
		}
	case "call":
		if state != "running" {
			out.Error = "sandbox is " + state
			return out
		}
		if err = c.Tool.ValidateTool(); err == nil {
			path, _ := wire.ToolsSocket(t.ID)
			var result wire.Result
			result, err = wire.Local(path).Call(ctx, c.Tool)
			if err == nil {
				out.Result = &result
			}
		}
		if err != nil {
			out.Error = err.Error()
		}
		return out
	default:
		out.Error = "unknown worker operation"
		return out
	}
	return w.after(t, out, err)
}
func (w *worker) after(t Task, out observation, operationErr error) observation {
	state, err := w.inspect(t)
	out.State = state
	if err = errors.Join(operationErr, err); err != nil {
		out.Error = err.Error()
	}
	return out
}
