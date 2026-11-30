//go:build linux

package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"

	"github.com/hejw/likedocker/internal/state"
)

// ExecInContainer runs a command inside a running container's namespaces by
// shelling out to nsenter against the container's PID. nsenter (from util-linux)
// joins the target's mount/UTS/IPC/PID namespaces and executes the command.
func ExecInContainer(st *state.Store, id string, args []string) error {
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

	// nsenter -t <pid> -m -u -i -n -p -- <cmd...>
	nsenterArgs := []string{
		"-t", strconv.Itoa(c.PID),
		"-m", "-u", "-i", "-n", "-p",
		"--",
	}
	nsenterArgs = append(nsenterArgs, args...)

	cmd := exec.Command("nsenter", nsenterArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
