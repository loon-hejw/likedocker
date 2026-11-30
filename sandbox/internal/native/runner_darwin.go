package native

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"syscall"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/wire"
	"golang.org/x/sys/unix"
)

//go:embed task.sb
var basePolicy string

func (m *Manager) execute(ctx context.Context, dir, network string, req wire.Request) (wire.Result, error) {
	workspace, err := filepath.EvalSymlinks(filepath.Join(dir, "workspace"))
	if err != nil {
		return wire.Result{}, err
	}
	home := filepath.Join(dir, "home")
	temp := filepath.Join(dir, "tmp")
	runtimeBin := filepath.Join(m.runtimeDir, "bin")
	venv := filepath.Join(workspace, ".venv")
	env := []string{"HOME=" + home, "TMPDIR=" + temp, "PATH=" + filepath.Join(venv, "bin") + ":" + runtimeBin,
		"PWD=" + workspace, "VIRTUAL_ENV=" + venv, "LANG=en_US.UTF-8", "PYTHONNOUSERSITE=1",
		"SHELL=" + filepath.Join(runtimeBin, "sh"), "npm_config_script_shell=" + filepath.Join(runtimeBin, "sh"),
		"PIP_DISABLE_PIP_VERSION_CHECK=1", "npm_config_update_notifier=false", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0", "GIT_EXEC_PATH=" + filepath.Join(m.runtimeDir, "libexec/git-core"),
		"GIT_TEMPLATE_DIR=" + filepath.Join(m.runtimeDir, "share/git-core/templates"), "SSL_CERT_FILE=/private/etc/ssl/cert.pem"}
	// macOS /bin/sh dispatches to the system-selected POSIX shell.
	posixShell, err := os.Readlink("/private/var/select/sh")
	if errors.Is(err, os.ErrNotExist) {
		posixShell = "/bin/bash"
	} else if err != nil {
		return wire.Result{}, err
	}
	switch posixShell {
	case "/bin/bash", "/bin/dash", "/bin/zsh":
	default:
		return wire.Result{}, fmt.Errorf("unknown macOS /bin/sh interpreter %q", posixShell)
	}
	args := []string{"-D", "RUNTIME=" + m.runtimeDir, "-D", "WORKSPACE=" + workspace, "-D", "TASKHOME=" + home, "-D", "TASKTMP=" + temp, "-D", "POSIXSH=" + posixShell}
	policy := basePolicy
	// realpath and getcwd need metadata on ancestors, not their contents or siblings.
	ancestors := map[string]bool{}
	for _, dir := range []string{m.runtimeDir, workspace} {
		for parent := filepath.Dir(dir); parent != "/"; parent = filepath.Dir(parent) {
			ancestors[parent] = true
		}
	}
	parents := make([]string, 0, len(ancestors))
	for p := range ancestors {
		parents = append(parents, p)
	}
	sort.Strings(parents)
	for i, p := range parents {
		key := fmt.Sprintf("PARENT%d", i)
		policy += "\n(allow file-read-metadata (literal (param \"" + key + "\")))"
		args = append(args, "-D", key+"="+p)
	}
	if network == "public" {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return wire.Result{}, err
		}
		proxy := m.serveProxy(listener)
		defer proxy.Close()
		port := listener.Addr().(*net.TCPAddr).Port
		policy += fmt.Sprintf("\n(allow network-outbound (remote tcp \"localhost:%d\"))", port)
		address := "http://" + listener.Addr().String()
		env = append(env, "http_proxy="+address, "https_proxy="+address, "HTTP_PROXY="+address, "HTTPS_PROXY="+address)
	} else if network != "none" {
		return wire.Result{}, errors.New("unknown network policy")
	}
	argv := append([]string(nil), req.Args...)
	if len(argv) == 0 {
		return wire.Result{}, errors.New("missing executable")
	}
	// Keep the Linux shell spelling useful for existing MCP clients.
	if argv[0] == "/bin/bash" || argv[0] == "/bin/sh" {
		argv[0] = filepath.Join(runtimeBin, filepath.Base(argv[0]))
	}
	args = append(args, "-p", policy, filepath.Join(runtimeBin, "env"), "--")
	args = append(args, argv...)
	seconds := req.Timeout
	if seconds == 0 {
		seconds = 120
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", args...)
	cmd.Dir = workspace
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	killGroup := sync.OnceValue(func() error {
		err := unix.Kill(-cmd.Process.Pid, unix.SIGKILL)
		if errors.Is(err, unix.ESRCH) {
			return nil
		}
		return err
	})
	cmd.Cancel = killGroup
	cmd.WaitDelay = 500 * time.Millisecond
	var out, stderr wire.Capture
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err = cmd.Run()
	if cmd.ProcessState == nil {
		return wire.Result{}, err
	}
	// Background children in the command's group must finish with their invocation.
	if e := killGroup(); e != nil {
		return wire.Result{}, fmt.Errorf("stop task process group: %w", e)
	}
	code := cmd.ProcessState.ExitCode()
	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		code = 128 + int(status.Signal())
	}
	return wire.Result{ExitCode: code, Stdout: out.String(), Stderr: stderr.String(), Truncated: out.Truncated || stderr.Truncated, TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)}, nil
}

func (m *Manager) toolBin() string { return filepath.Join(m.runtimeDir, "bin") }
func (m *Manager) python() string  { return filepath.Join(m.toolBin(), "python3") }
