// likedocker-guest is installed only inside the trusted template.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hejw/likedocker/internal/cachemount"
	"github.com/hejw/likedocker/internal/cgroups"
	"github.com/hejw/likedocker/internal/core/filetree"
	"github.com/hejw/likedocker/internal/core/netutil"
	"github.com/hejw/likedocker/internal/core/process"
	"github.com/hejw/likedocker/internal/core/safefs"
	"github.com/hejw/likedocker/internal/policy"
	"github.com/hejw/likedocker/internal/rpc"
	"github.com/mdlayher/vsock"
	"golang.org/x/sys/unix"
)

const userID = 1000

var toolEnv = []string{"PATH=/workspace/.venv/bin:/usr/local/bin:/usr/bin:/bin", "VIRTUAL_ENV=/workspace/.venv", "HOME=/home/sandbox", "USER=sandbox", "LOGNAME=sandbox", "LANG=C.UTF-8", "TMPDIR=/tmp"}

func asUser(c *exec.Cmd) {
	c.Dir = rpc.Workspace
	c.Env = toolEnv
	c.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: userID, Gid: userID}}
}

type installContext struct{}

type guestGate struct {
	sync.RWMutex
	closing bool
}

func runTool(ctx context.Context, req rpc.StageCommand, group string, image *rpc.GuestImage, proxyAddress string, stdout, stderr io.Writer) (rpc.Result, error) {
	p := activePolicy.Load()
	if err := p.CheckEnv(req.Env); err != nil {
		return rpc.Result{}, err
	}
	if image != nil {
		if err := p.CheckEnv(image.Env); err != nil {
			return rpc.Result{}, err
		}
	}
	if p != nil {
		req.Timeout = p.Timeout(req.Timeout)
		req.Env = p.TrustEnv(req.Env, policy.GuestCA)
	}
	dir, err := os.MkdirTemp(filepath.Join(group, "policy-workloads"), "exec-")
	if err != nil {
		return rpc.Result{}, err
	}
	defer os.Remove(dir)
	cg, err := os.Open(dir)
	if err != nil {
		return rpc.Result{}, err
	}
	defer cg.Close()
	kill, err := os.OpenFile(filepath.Join(dir, "cgroup.kill"), os.O_WRONLY, 0)
	if err != nil {
		return rpc.Result{}, err
	}
	defer kill.Close()
	ctx, cancel := process.WithTimeout(ctx, req.Timeout)
	defer cancel()
	caches := rpc.GuestCaches(ctx)
	mode := "image-exec"
	env := append([]string{}, toolEnv...)
	if image != nil {
		env = process.AppendImageEnv([]string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/home/sandbox", "TMPDIR=/tmp"}, image.Env)
	} else {
		mode = "workspace-exec"
	}
	req.Env = netutil.ProxyEnv(append(env, req.Env...), proxyAddress)
	for _, c := range caches {
		m := cachemount.Mount{Tool: c.Tool}
		req.Env = append(req.Env, m.Variable()+"="+m.Target())
	}
	if req.WorkingDir == "" && image != nil {
		req.WorkingDir = image.WorkingDir
	}
	if req.WorkingDir == "" {
		req.WorkingDir = rpc.Workspace
		if image != nil {
			req.WorkingDir = "/"
		}
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return rpc.Result{}, err
	}
	cmd := exec.CommandContext(ctx, "/proc/self/exe", mode, string(raw))
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if image != nil && image.Writable {
		cmd.Env = append(cmd.Env, "LIKEDOCKER_IMAGE_WRITABLE=1")
	}
	if cacheDisk, installing := ctx.Value(installContext{}).(bool); installing {
		cmd.Env = append(cmd.Env, "LIKEDOCKER_PACKAGE_INSTALL=1")
		if cacheDisk {
			cmd.Env = append(cmd.Env, "LIKEDOCKER_INSTALL_CACHE_DISK=1")
		}
	}
	if len(caches) > 0 {
		data, _ := json.Marshal(caches)
		cmd.Env = append(cmd.Env, "LIKEDOCKER_HELPER_CACHES="+string(data))
	}
	if p != nil {
		config, err := json.Marshal(p)
		if err != nil {
			return rpc.Result{}, err
		}
		cmd.Env = append(cmd.Env, "LIKEDOCKER_HELPER_POLICY="+string(config))
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWNS | unix.CLONE_NEWPID | unix.CLONE_NEWIPC}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = req.Stdin, stdout, stderr
	cmd.SysProcAttr.UseCgroupFD = true
	cmd.SysProcAttr.CgroupFD = int(cg.Fd())
	cmd.Cancel = func() error { _, e := kill.WriteString("1"); return e }
	result, err := process.RunLimited(ctx, cmd, p.OutputLimit())
	if _, e := kill.WriteString("1"); e != nil {
		return rpc.Result{}, fmt.Errorf("reap task processes: %w", e)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, e := os.ReadFile(filepath.Join(dir, "cgroup.events"))
		if e != nil {
			return rpc.Result{}, e
		}
		if strings.Contains(string(data), "populated 0\n") {
			break
		}
		if time.Now().After(deadline) {
			return rpc.Result{}, errors.New("guest cgroup did not drain")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return rpc.ProcessResult(result), err
}

func workspaceFile(op, path string) error {
	if os.Geteuid() != userID {
		return errors.New("workspace helper requires sandbox identity")
	}
	root, err := os.OpenRoot(rpc.Workspace)
	if err != nil {
		return err
	}
	defer root.Close()
	if op == rpc.OpTree {
		var req rpc.Request
		if err := json.NewDecoder(io.LimitReader(os.Stdin, rpc.MaxMessage)).Decode(&req); err != nil {
			return err
		}
		p := &policy.Policy{DenyRead: req.TreeDeny}
		tree, err := rpc.DirectoryTree(root, req, p.PermitsRead)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(tree.Data)
		return err
	}
	if op == rpc.OpWrite {
		data, err := safefs.ReadLimited(os.Stdin, rpc.MaxFile)
		if err != nil {
			return err
		}
		return safefs.WriteFile(root, path, data)
	}
	var check func(string) bool
	if raw := os.Getenv("LIKEDOCKER_FILE_POLICY"); raw != "" {
		var p policy.Policy
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return err
		}
		check = p.PermitsRead
	}
	if op == rpc.OpCacheDigest {
		digest, err := cachemount.FileDigest(context.Background(), rpc.Workspace, check)(path)
		if err != nil {
			return err
		}
		_, err = io.WriteString(os.Stdout, digest)
		return err
	}
	data, err := safefs.ReadFileChecked(root, path, check)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(data)
	return err
}

type hostOnly struct{ net.Listener }

func (l hostOnly) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if a, ok := c.RemoteAddr().(*vsock.Addr); ok && a.ContextID == vsock.Host {
			return c, nil
		}
		c.Close()
	}
}

func serve() error {
	pid1Service := os.Getenv("LIKEDOCKER_PID1_SERVICE") == "1"
	if pid1Service {
		unix.CloseOnExec(3)
	}
	groups, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return err
	}
	var cg string
	for line := range strings.SplitSeq(string(groups), "\n") {
		if v, ok := strings.CutPrefix(line, "0::"); ok {
			cg = filepath.Join("/sys/fs/cgroup", v)
			break
		}
	}
	if cg == "" {
		return errors.New("cgroup v2 delegation is required")
	}
	// A delegated systemd unit needs an empty parent to enable domain controllers.
	if cg != "/sys/fs/cgroup" {
		agent := filepath.Join(cg, "agent")
		if err := os.MkdirAll(agent, 0755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(agent, "cgroup.procs"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
			return err
		}
	}
	if err := setGuestPids(cg, cgroups.DefaultPidsMax); err != nil {
		return err
	}
	l, err := vsock.Listen(rpc.AgentPort, nil)
	if err != nil {
		return err
	}
	defer l.Close()
	kernelArgs, err := os.ReadFile("/proc/cmdline")
	if err != nil {
		return err
	}
	proxyAddress := ""
	if slices.Contains(strings.Fields(string(kernelArgs)), "likedocker.egress=1") {
		proxy, err := net.Listen("tcp4", "127.0.0.1:3128")
		if err != nil {
			return err
		}
		defer proxy.Close()
		proxyAddress = "http://" + proxy.Addr().String()
		go netutil.Forward(proxy, func() (net.Conn, error) { return vsock.Dial(vsock.Host, rpc.ProxyPort, nil) })
	}
	writable := slices.Contains(strings.Fields(string(kernelArgs)), "likedocker.writable-root=1")
	install := writable && slices.Contains(strings.Fields(string(kernelArgs)), "likedocker.package-install=1")
	var image *rpc.GuestImage
	fields := strings.Fields(string(kernelArgs))
	cacheDevice := ""
	for _, arg := range fields {
		if v, ok := strings.CutPrefix(arg, "likedocker.cache="); ok {
			cacheDevice = v
		}
	}
	if cacheDevice != "" {
		if cacheDevice != "vdb" && cacheDevice != "vdc" {
			return errors.New("invalid cache disk assignment")
		}
		if err = os.MkdirAll(guestCacheBase, 0700); err != nil {
			return err
		}
		if err = unix.Mount("/dev/"+cacheDevice, guestCacheBase, "ext4", unix.MS_NODEV|unix.MS_NOSUID|unix.MS_NOEXEC, ""); err != nil {
			return fmt.Errorf("mount dependency cache disk: %w", err)
		}
		var bytes, inodes uint64
		for _, arg := range fields {
			key, v, _ := strings.Cut(arg, "=")
			if key != "likedocker.cache-bytes" && key != "likedocker.cache-inodes" {
				continue
			}
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				return err
			}
			if key == "likedocker.cache-bytes" {
				bytes = n
			} else {
				inodes = n
			}
		}
		if err := cachemount.CheckCapacity(guestCacheBase, bytes, inodes); err != nil {
			return err
		}
		if err = os.Chmod(guestCacheBase, 0700); err != nil {
			return err
		}
	}
	if cacheDevice != "vdb" {
		image, err = mountImage(writable)
	}
	if err != nil {
		return err
	}
	if image != nil {
		image.Writable = writable
	}
	var toolsInFlight guestGate
	var writableExec sync.Mutex
	server := rpc.NewServer(func(ctx context.Context, req rpc.Request) (rpc.Result, error) {
		if req.Op == rpc.OpInstall || req.Op == rpc.OpShutdown {
			toolsInFlight.Lock()
			defer toolsInFlight.Unlock()
		} else {
			toolsInFlight.RLock()
			defer toolsInFlight.RUnlock()
		}
		if toolsInFlight.closing {
			return rpc.Result{}, errors.New("VM stopping")
		}
		if req.Op == rpc.OpShutdown {
			toolsInFlight.closing = true
		}
		if req.Op == rpc.OpInstall {
			if !install || image == nil {
				return rpc.Result{}, errors.New("package installation is disabled")
			}
			if err := rpc.ValidatePackages(req.Args); err != nil {
				return rpc.Result{}, err
			}
			return runTool(context.WithValue(ctx, installContext{}, cacheDevice != ""), rpc.StageCommand{Args: req.Args, WorkingDir: "/"}, cg, image, proxyAddress, nil, nil)
		}
		if writable && req.Op == rpc.OpExec {
			writableExec.Lock()
			defer writableExec.Unlock()
		}
		switch req.Op {
		case rpc.OpPolicy:
			return rpc.Result{}, configurePolicy(req.Data, cg)
		case rpc.OpWorkspacePrepare:
			return prepareProject()
		case rpc.OpHealth:
			var caps []byte
			if pid1Service {
				caps = []byte(rpc.Sealed)
			}
			if image != nil {
				ready := "ready:oci"
				if writable {
					ready += ":rw"
				}
				if install {
					ready += ":install"
				}
				return rpc.Result{Stdout: ready, Data: caps}, nil
			}
			return rpc.Result{Stdout: "ready", Data: caps}, nil
		case rpc.OpShutdown:
			if pid1Service {
				return rpc.Result{TakeReply: handoffShutdown}, nil
			}
			f, err := os.Open("/")
			if err != nil {
				return rpc.Result{}, err
			}
			defer f.Close()
			if err = unix.Syncfs(int(f.Fd())); err != nil {
				return rpc.Result{}, err
			}
			return rpc.Result{AfterSend: func() {
				if err := requestGuestShutdown(); err != nil {
					fmt.Fprintln(os.Stderr, "request guest shutdown:", err)
				}
			}}, nil
		}
		validation := req
		if validation.Op == rpc.OpCacheDigest {
			validation.Op = rpc.OpRead
		}
		if err := validation.ValidateTool(); err != nil {
			return rpc.Result{}, err
		}
		if req.Op == rpc.OpExec {
			return runTool(ctx, rpc.StageCommand{Args: req.Args, Timeout: req.Timeout, Env: req.Env, WorkingDir: req.WorkingDir}, cg, image, proxyAddress, req.Stdout, req.Stderr)
		}
		c := exec.CommandContext(ctx, "/proc/self/exe", "file", req.Op, req.Path)
		asUser(c)
		if p := activePolicy.Load(); p != nil && len(p.DenyRead) > 0 {
			b, err := json.Marshal(p)
			if err != nil {
				return rpc.Result{}, err
			}
			c.Env = append(append([]string{}, c.Env...), "LIKEDOCKER_FILE_POLICY="+string(b))
		}
		c.Stdin = bytes.NewReader(req.Data)
		if req.Op == rpc.OpTree {
			raw, err := json.Marshal(req)
			if err != nil {
				return rpc.Result{}, err
			}
			c.Stdin = bytes.NewReader(raw)
		}
		data, err := c.Output()
		if e, ok := err.(*exec.ExitError); ok {
			return rpc.Result{}, fmt.Errorf("workspace: %s", strings.TrimSpace(string(e.Stderr)))
		}
		return rpc.Result{Data: data}, err
	}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Also drain a cancelled vsock call until its guest process has exited.
		toolsInFlight.Lock()
		defer toolsInFlight.Unlock()
		if toolsInFlight.closing {
			http.Error(w, "VM stopping", 503)
			return
		}
		projectFiles(w, r)
	}), stageServer(&toolsInFlight, cg, image, proxyAddress))
	server.Handler = rpc.WithGuestCacheRoutes(server.Handler, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			toolsInFlight.Lock()
			defer toolsInFlight.Unlock()
		} else {
			toolsInFlight.RLock()
			defer toolsInFlight.RUnlock()
		}
		if toolsInFlight.closing {
			http.Error(w, "VM stopping", 503)
			return
		}
		if r.Method == http.MethodDelete {
			events, e := os.ReadFile(filepath.Join(cg, "policy-workloads", "cgroup.events"))
			if !errors.Is(e, os.ErrNotExist) && (e != nil || !strings.Contains(string(events), "populated 0\n")) {
				http.Error(w, "workloads have not drained", 409)
				return
			}
		}
		guestCacheTransfer(w, r)
	}))
	return server.Serve(hostOnly{l})
}

func main() {
	var err error
	if len(os.Args) == 3 && os.Args[1] == "dependency-cache" {
		err = cacheHelper(os.Args[2])
	} else if len(os.Args) == 4 && os.Args[1] == "file" {
		err = workspaceFile(os.Args[2], os.Args[3])
	} else if len(os.Args) == 3 && (os.Args[1] == "image-exec" || os.Args[1] == "workspace-exec") {
		err = runImageCommand(os.Args[2], os.Args[1] == "image-exec")
	} else if len(os.Args) >= 2 && (os.Args[1] == "stage-import" || os.Args[1] == "stage-export") {
		err = stageFile(os.Args[1:])
	} else if len(os.Args) >= 2 && (os.Args[1] == "project-export" || os.Args[1] == "project-stage") {
		err = projectHelper(os.Args[1:])
	} else if os.Getpid() == 1 {
		err = guestInit()
	} else {
		err = serve()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, filetree.ErrArchiveLimit) {
			os.Exit(65)
		}
		os.Exit(1)
	}
}
