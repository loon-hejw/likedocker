package policy

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// DropPrivileges seals the user process after its namespaces and mounts are ready.
func DropPrivileges() error { return dropPrivileges(false) }

// DropProcessPrivileges also seals the other runtime threads of a resident helper.
func DropProcessPrivileges() error {
	// Credential changes during setup may have reset dumpability.
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		return err
	}
	return dropPrivileges(true)
}

func dropPrivileges(allThreads bool) error {
	prctl := unix.Prctl
	if allThreads {
		prctl = func(op int, a, b, c, d uintptr) error {
			_, _, errno := syscall.AllThreadsSyscall6(unix.SYS_PRCTL, uintptr(op), a, b, c, d, 0)
			if errno != 0 {
				return errno
			}
			return nil
		}
	}
	if err := prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	for cap := uintptr(0); ; cap++ {
		_, err := unix.PrctlRetInt(unix.PR_CAPBSET_READ, cap, 0, 0, 0)
		if errors.Is(err, unix.EINVAL) {
			break
		}
		if err != nil {
			return err
		}
		if err = prctl(unix.PR_CAPBSET_DROP, cap, 0, 0, 0); err != nil {
			return err
		}
	}
	if err := prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0); err != nil {
		return err
	}
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var empty [2]unix.CapUserData
	if !allThreads {
		return unix.Capset(&header, &empty[0])
	}
	_, _, errno := syscall.AllThreadsSyscall(unix.SYS_CAPSET, uintptr(unsafe.Pointer(&header)), uintptr(unsafe.Pointer(&empty[0])), 0)
	runtime.KeepAlive(&header)
	runtime.KeepAlive(&empty)
	if errno != 0 {
		return errno
	}
	return nil
}
