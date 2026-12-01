package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/hejw/likedocker/internal/cgroups"
	"github.com/hejw/likedocker/internal/state"
	"golang.org/x/sys/unix"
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
		proc, err := payloadProc(c.PID)
		if err != nil {
			return err
		}
		defer proc.Close()
		exe, err := os.Open("/proc/self/exe")
		if err != nil {
			return err
		}
		defer exe.Close()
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
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Credential: &syscall.Credential{Uid: 0, Gid: 0, Groups: []uint32{}}, UseCgroupFD: true, CgroupFD: int(group.Fd())}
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

// Wait without reaping the session leader until signal forwarding has stopped,
// so its group ID cannot be recycled underneath the forwarder.
func runForegroundExec(cmd *exec.Cmd) error {
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		return err
	}
	pid := cmd.Process.Pid
	done := make(chan struct{})
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		for {
			select {
			case s := <-signals:
				_ = unix.Kill(-pid, s.(syscall.Signal))
			case <-done:
				return
			}
		}
	}()
	var err error
	for {
		err = unix.Waitid(unix.P_PID, pid, nil, unix.WEXITED|unix.WNOWAIT, nil)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	close(done)
	<-joined
	if e := cmd.Wait(); e != nil {
		return e
	}
	return err
}
