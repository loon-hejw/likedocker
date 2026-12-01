package process

import (
	"errors"

	"golang.org/x/sys/unix"
)

func waitExited(pid int) error {
	for {
		err := unix.Waitid(unix.P_PID, pid, nil, unix.WEXITED|unix.WNOWAIT, nil)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

func killProcessGroup(pid int) error { return unix.Kill(-pid, unix.SIGKILL) }
