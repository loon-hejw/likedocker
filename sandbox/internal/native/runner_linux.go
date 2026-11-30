package native

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/wire"
)

func (m *Manager) toolBin() string { return filepath.Join(m.runtimeDir, "rootfs", "usr", "bin") }
func (m *Manager) python() string  { return "/usr/bin/python3" }

func (m *Manager) execute(ctx context.Context, dir, network string, req wire.Request) (wire.Result, error) {
	var result wire.Result
	root := filepath.Join(m.runtimeDir, "rootfs")
	args := []string{
		"--unshare-user", "--disable-userns", "--unshare-ipc", "--unshare-pid", "--unshare-net",
		"--unshare-uts", "--unshare-cgroup-try", "--uid", "1000", "--gid", "1000", "--cap-drop", "ALL",
		"--new-session", "--die-with-parent", "--as-pid-1", "--hostname", "sandbox",
		"--ro-bind", filepath.Join(root, "usr"), "/usr", "--ro-bind", filepath.Join(root, "etc"), "/etc",
		"--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/sbin", "/sbin",
		"--proc", "/proc", "--dev", "/dev", "--dir", "/run",
		"--bind", filepath.Join(dir, "workspace"), "/workspace", "--bind", filepath.Join(dir, "home"), "/home/sandbox",
		"--bind", filepath.Join(dir, "tmp"), "/tmp", "--chdir", "/workspace", "--clearenv",
		"--setenv", "PATH", "/workspace/.venv/bin:/usr/local/bin:/usr/bin:/bin",
		"--setenv", "HOME", "/home/sandbox", "--setenv", "TMPDIR", "/tmp", "--setenv", "VIRTUAL_ENV", "/workspace/.venv",
		"--setenv", "SHELL", "/bin/bash", "--setenv", "LANG", "C.UTF-8", "--setenv", "PYTHONNOUSERSITE", "1",
		"--setenv", "PIP_DISABLE_PIP_VERSION_CHECK", "1", "--setenv", "npm_config_update_notifier", "false",
		"--setenv", "GIT_TERMINAL_PROMPT", "0", "--seccomp", "3",
	}
	if runtime.GOARCH == "amd64" {
		args = append(args, "--symlink", "usr/lib64", "/lib64")
	}
	argv := req.Args
	switch network {
	case "none":
	case "public":
		// Only this proxy socket crosses the otherwise private network namespace.
		temp, err := os.MkdirTemp("", "lksb-proxy-")
		if err != nil {
			return result, err
		}
		defer os.RemoveAll(temp)
		socket := filepath.Join(temp, "http.sock")
		l, err := net.Listen("unix", socket)
		if err != nil {
			return result, err
		}
		server := m.serveProxy(l)
		defer server.Close()
		args = append(args, "--ro-bind", socket, wire.NativeProxySocket)
		argv = append([]string{"/usr/local/bin/likedocker-guest", "proxy-exec"}, argv...)
	default:
		return result, fmt.Errorf("unknown network policy %q", network)
	}
	args = append(args, "--remount-ro", "/", "--")
	args = append(args, argv...)
	filter, err := socketFilter()
	if err != nil {
		return result, err
	}
	defer filter.Close()
	seconds := req.Timeout
	if seconds == 0 {
		seconds = 120
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	// These files are collected from the same Debian package set as the rootfs.
	// The bundled loader also runs on hosts with a different libc.
	tools := filepath.Join(m.runtimeDir, "host-tools")
	cmd := exec.CommandContext(ctx, filepath.Join(tools, "ld.so"),
		append([]string{"--inhibit-cache", "--library-path", filepath.Join(tools, "lib"), filepath.Join(tools, "bwrap")}, args...)...)
	cmd.ExtraFiles = []*os.File{filter}
	cmd.Env = []string{"LC_ALL=C"}
	cmd.WaitDelay = 500 * time.Millisecond
	var stdout, stderr wire.Capture
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if cmd.ProcessState == nil {
		return result, fmt.Errorf("start packaged bubblewrap: %w", err)
	}
	code := cmd.ProcessState.ExitCode()
	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		code = 128 + int(status.Signal())
	}
	return wire.Result{ExitCode: code, Stdout: stdout.String(), Stderr: stderr.String(),
		Truncated: stdout.Truncated || stderr.Truncated, TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)}, nil
}
