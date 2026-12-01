package filetree

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func cloneFile(src, dst string) (bool, error) {
	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return false, err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false, err
	}
	err = unix.IoctlFileClone(int(out.Fd()), int(in.Fd()))
	if err != nil {
		closeErr := errors.Join(out.Close(), os.Remove(dst))
		if errors.Is(err, unix.EXDEV) || errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.ENOTTY) || errors.Is(err, unix.EINVAL) {
			return false, closeErr
		}
		return false, errors.Join(err, closeErr)
	}
	if err = errors.Join(out.Chmod(info.Mode().Perm()), out.Close()); err != nil {
		return true, err
	}
	return true, os.Chtimes(dst, info.ModTime(), info.ModTime())
}
