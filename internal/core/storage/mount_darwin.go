package storage

import "golang.org/x/sys/unix"

func mountRoot(fd int) (bool, error) {
	var here, parent unix.Stat_t
	if err := unix.Fstat(fd, &here); err != nil {
		return false, err
	}
	if err := unix.Fstatat(fd, "..", &parent, 0); err != nil {
		return false, err
	}
	return here.Dev != parent.Dev, nil
}
