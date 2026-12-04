package procman

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
)

// OpenPTY opens both ends in the same devpts instance without resolving a
// slave by its filesystem name (the caller may be in a private mount namespace).
func OpenPTY(rows, cols uint16) (master, slave *os.File, err error) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	master = os.NewFile(uintptr(fd), "pty master")
	if err = unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		master.Close()
		return nil, nil, err
	}
	s, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCGPTPEER, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC)
	if e != 0 {
		master.Close()
		return nil, nil, e
	}
	slave = os.NewFile(s, "pty slave")
	if rows == 0 {
		rows, cols = 24, 80
	}
	if err = Resize(master, rows, cols); err != nil {
		slave.Close()
		master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}

func Resize(master *os.File, rows, cols uint16) error {
	if rows == 0 || cols == 0 {
		return errors.New("invalid terminal dimensions")
	}
	raw, err := master.SyscallConn()
	if err != nil {
		return err
	}
	var ioctlErr error
	err = raw.Control(func(fd uintptr) {
		ioctlErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Row: rows, Col: cols})
	})
	return errors.Join(err, ioctlErr)
}
