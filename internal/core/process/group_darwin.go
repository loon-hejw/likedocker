package process

import (
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// waitid(P_PID, WNOWAIT) observes an exited child without releasing its PID.
// Darwin can also report a stopped child for WEXITED.
func waitExited(pid int) error {
	const pPID = 1
	var info [128]uint32
	for {
		_, _, err := unix.Syscall6(unix.SYS_WAITID, pPID, uintptr(pid), uintptr(unsafe.Pointer(&info[0])), unix.WEXITED|unix.WNOWAIT, 0, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != 0 {
			return err
		}
		switch info[2] {
		case 1, 2, 3:
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func killProcessGroup(pid int) error {
	err := unix.Kill(-pid, unix.SIGKILL)
	if !errors.Is(err, unix.EPERM) {
		return err
	}
	// XNU reports EPERM for a process group containing only zombies.
	ps, e := unix.SysctlKinfoProcSlice("kern.proc.pgrp", pid)
	if e != nil {
		return errors.Join(err, e)
	}
	for _, p := range ps {
		if p.Proc.P_stat != 5 {
			return err
		}
	}
	return nil
}
