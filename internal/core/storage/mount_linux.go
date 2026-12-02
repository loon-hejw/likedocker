package storage

import "golang.org/x/sys/unix"

func mountRoot(fd int) (bool, error) {
	var here, parent unix.Statx_t
	if err := unix.Statx(fd, "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &here); err != nil {
		return false, err
	}
	if err := unix.Statx(fd, "..", 0, unix.STATX_MNT_ID, &parent); err != nil {
		return false, err
	}
	return here.Mask&parent.Mask&unix.STATX_MNT_ID != 0 && here.Mnt_id != parent.Mnt_id, nil
}
