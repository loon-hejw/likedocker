package safefs

import (
	"golang.org/x/sys/unix"
	"os"
	"runtime"
	"unsafe"
)

func descriptorPath(f *os.File) (string, error) {
	var b [unix.PathMax]byte
	_, _, errno := unix.Syscall(unix.SYS_FCNTL, f.Fd(), unix.F_GETPATH, uintptr(unsafe.Pointer(&b[0])))
	runtime.KeepAlive(f)
	if errno != 0 {
		return "", errno
	}
	return unix.ByteSliceToString(b[:]), nil
}
