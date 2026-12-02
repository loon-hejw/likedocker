package runtime

import (
	"debug/elf"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"

	"github.com/hejw/likedocker/internal/cgroups"
	"github.com/hejw/likedocker/internal/state"
)

// ExecInContainer runs a command inside a running container's namespaces by
// shelling out to nsenter against the container's PID. nsenter (from util-linux)
// joins the target's mount, UTS, IPC, network and PID namespaces and executes the command.
func ExecInContainer(st *state.Store, id string, args []string) error {
	return ExecWithIO(st, id, args, os.Stdin, os.Stdout, os.Stderr)
}

func ExecWithIO(st *state.Store, id string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	c, err := st.Load(id)
	if err != nil {
		return err
	}
	if err := st.Reconcile(c); err != nil {
		return err
	}
	if c.Status != state.StatusRunning {
		return fmt.Errorf("container %q is not running (status %q)", id, c.Status)
	}
	if len(args) == 0 {
		return fmt.Errorf("exec requires a command")
	}

	if c.Restricted {
		exe, err := os.Open("/proc/self/exe")
		if err != nil {
			return err
		}
		defer exe.Close()
		if err := checkForegroundHelper(exe); err != nil {
			return err
		}
		proc, err := payloadProc(c.PID)
		if err != nil {
			return err
		}
		defer proc.Close()
		group, err := cgroups.FromID(c.CgroupID).Open()
		if err != nil {
			return err
		}
		defer group.Close()
		target := "/proc/self/fd/4"
		flags := []string{
			"--preserve-credentials", "--setuid=0", "--setgid=0", "--user=" + target + "/ns/user", "--mount=" + target + "/ns/mnt",
			"--pid=" + target + "/ns/pid", "--ipc=" + target + "/ns/ipc",
			"--uts=" + target + "/ns/uts", "--net=" + target + "/ns/net",
			"--root=" + target + "/root", "--wd=" + target + "/root",
			"--", "/proc/self/fd/3", PayloadExec,
		}
		cmd := exec.Command("nsenter", append(flags, args...)...)
		cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
		imageEnv, _ := json.Marshal(c.ImageEnv)
		explicitEnv, _ := json.Marshal(c.Env)
		cmd.Env = append(cmd.Env, envImage+"="+string(imageEnv), envExplicit+"="+string(explicitEnv), envWorkdir+"="+c.WorkingDir)
		cmd.ExtraFiles = []*os.File{exe, proc}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Pdeathsig: syscall.SIGKILL, Credential: &syscall.Credential{Uid: 0, Gid: 0, Groups: []uint32{}}, UseCgroupFD: true, CgroupFD: int(group.Fd())}
		return runForegroundExec(cmd)
	}
	// nsenter -t <pid> -m -u -i -n -p -- <cmd...>
	nsenterArgs := []string{
		"-t", strconv.Itoa(c.PID),
		"-m", "-u", "-i", "-n", "-p",
		"--",
	}
	nsenterArgs = append(nsenterArgs, args...)

	cmd := exec.Command("nsenter", nsenterArgs...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

// The workload root must never supply a loader to the namespace setup helper.
func checkForegroundHelper(exe *os.File) error {
	const message = "restricted exec requires the static Linux build from make build-linux"
	if _, _, err := syscall.AllThreadsSyscall(syscall.SYS_GETPID, 0, 0, 0); err != 0 {
		return fmt.Errorf("%s: %w", message, err)
	}
	binary, err := elf.NewFile(exe)
	if err != nil {
		return err
	}
	for _, p := range binary.Progs {
		if p.Type == elf.PT_INTERP {
			return fmt.Errorf("%s: executable uses a dynamic loader", message)
		}
	}
	return nil
}

// The pipe belongs to this CLI. Signals queue during nsenter startup and EOF
// reaches the in-namespace waiter even if the CLI is killed without cleanup.
func runForegroundExec(cmd *exec.Cmd) error {
	reader, control, err := os.Pipe()
	if err != nil {
		return err
	}
	defer control.Close()
	cmd.ExtraFiles = append(cmd.ExtraFiles, reader)
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer signal.Stop(signals)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := cmd.Start(); err != nil {
		reader.Close()
		return err
	}
	reader.Close()
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	for {
		select {
		case sig := <-signals:
			_, _ = control.Write([]byte{byte(sig.(syscall.Signal))})
		case err := <-wait:
			return err
		}
	}
}
