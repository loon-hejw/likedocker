// likedocker-guest is installed only inside the trusted template.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/wire"
	"github.com/mdlayher/vsock"
	"golang.org/x/sys/unix"
)

const userID = 1000

var toolEnv = []string{"PATH=/workspace/.venv/bin:/usr/local/bin:/usr/bin:/bin", "VIRTUAL_ENV=/workspace/.venv", "HOME=/home/sandbox", "USER=sandbox", "LOGNAME=sandbox", "LANG=C.UTF-8", "TMPDIR=/tmp", "http_proxy=http://127.0.0.1:3128", "https_proxy=http://127.0.0.1:3128", "HTTPS_PROXY=http://127.0.0.1:3128", "no_proxy=localhost,127.0.0.1,::1"}

func asUser(c *exec.Cmd) {
	c.Dir = wire.Workspace
	c.Env = toolEnv
	c.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: userID, Gid: userID}}
}
func execTool(ctx context.Context, req wire.Request, group string) (wire.Result, error) {
	dir, err := os.MkdirTemp(group, "exec-")
	if err != nil {
		return wire.Result{}, err
	}
	defer os.Remove(dir)
	cg, err := os.Open(dir)
	if err != nil {
		return wire.Result{}, err
	}
	defer cg.Close()
	kill, err := os.OpenFile(filepath.Join(dir, "cgroup.kill"), os.O_WRONLY, 0)
	if err != nil {
		return wire.Result{}, err
	}
	defer kill.Close()
	timeout := req.Timeout
	if timeout == 0 {
		timeout = 120
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	// Resolve the executable only after switching to the guest user and its task PATH.
	cmd := exec.CommandContext(ctx, "/usr/bin/env", append([]string{"--"}, req.Args...)...)
	asUser(cmd)
	cmd.SysProcAttr.UseCgroupFD = true
	cmd.SysProcAttr.CgroupFD = int(cg.Fd())
	cmd.Cancel = func() error { _, e := kill.WriteString("1"); return e }
	cmd.WaitDelay = 500 * time.Millisecond
	var stdout, stderr wire.Capture
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if _, e := kill.WriteString("1"); e != nil {
		return wire.Result{}, fmt.Errorf("reap task processes: %w", e)
	}
	if cmd.ProcessState == nil {
		return wire.Result{}, err
	}
	return wire.Result{ExitCode: cmd.ProcessState.ExitCode(), Stdout: stdout.String(), Stderr: stderr.String(), Truncated: stdout.Truncated || stderr.Truncated, TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)}, nil
}
func workspaceFile(op, path string) error {
	if os.Geteuid() != userID {
		return errors.New("workspace helper requires sandbox identity")
	}
	root, err := os.OpenRoot(wire.Workspace)
	if err != nil {
		return err
	}
	defer root.Close()
	if op == "write" {
		data, err := wire.ReadLimited(os.Stdin, wire.MaxFile)
		if err != nil {
			return err
		}
		return wire.WriteFile(root, path, data)
	}
	data, err := wire.ReadFile(root, path)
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
	l, err := vsock.Listen(wire.AgentPort, nil)
	if err != nil {
		return err
	}
	defer l.Close()
	proxy, err := net.Listen("tcp4", "127.0.0.1:3128")
	if err != nil {
		return err
	}
	defer proxy.Close()
	var toolsInFlight sync.RWMutex
	wire.Serve(hostOnly{l}, func(ctx context.Context, req wire.Request) (wire.Result, error) {
		toolsInFlight.RLock()
		defer toolsInFlight.RUnlock()
		switch req.Op {
		case "project_prepare":
			return prepareProject()
		case "health":
			return wire.Result{Stdout: "ready"}, nil
		case "shutdown":
			f, err := os.Open("/")
			if err != nil {
				return wire.Result{}, err
			}
			defer f.Close()
			if err = unix.Syncfs(int(f.Fd())); err != nil {
				return wire.Result{}, err
			}
			return wire.Result{AfterSend: func() {
				if err := exec.Command("/usr/bin/systemctl", "--no-block", "reboot").Run(); err != nil {
					fmt.Fprintln(os.Stderr, "request guest shutdown:", err)
				}
			}}, nil
		}
		if err := req.ValidateTool(); err != nil {
			return wire.Result{}, err
		}
		if req.Op == "exec" {
			return execTool(ctx, req, cg)
		}
		c := exec.CommandContext(ctx, "/proc/self/exe", "file", req.Op, req.Path)
		asUser(c)
		c.Stdin = bytes.NewReader(req.Data)
		data, err := c.Output()
		if e, ok := err.(*exec.ExitError); ok {
			return wire.Result{}, fmt.Errorf("workspace: %s", strings.TrimSpace(string(e.Stderr)))
		}
		return wire.Result{Data: data}, err
	}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Also drain a cancelled vsock call until its guest process has exited.
		toolsInFlight.Lock()
		defer toolsInFlight.Unlock()
		projectFiles(w, r)
	}))
	for {
		c, err := proxy.Accept()
		if err != nil {
			return err
		}
		go func() {
			up, err := vsock.Dial(vsock.Host, wire.ProxyPort, nil)
			if err != nil {
				c.Close()
				return
			}
			wire.Relay(c, up)
		}()
	}
}
func main() {
	var err error
	if len(os.Args) == 4 && os.Args[1] == "file" {
		err = workspaceFile(os.Args[2], os.Args[3])
	} else if len(os.Args) >= 2 && (os.Args[1] == "project-export" || os.Args[1] == "project-stage") {
		err = projectHelper(os.Args[1:])
	} else if len(os.Args) >= 3 && os.Args[1] == "proxy-exec" {
		var code int
		code, err = proxyExec(os.Args[2:])
		if err == nil {
			os.Exit(code)
		}
	} else {
		err = serve()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
