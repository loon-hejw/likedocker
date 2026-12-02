package safefs

import (
	"os"

	"golang.org/x/sys/unix"
)

// OpenPhysicalDirectory pins a directory without following any symbolic links.
func OpenPhysicalDirectory(path string) (*os.File, error) {
	fd, err := unix.Openat2(unix.AT_FDCWD, path, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_CLOEXEC | unix.O_DIRECTORY | unix.O_NOFOLLOW,
		Resolve: unix.RESOLVE_NO_SYMLINKS,
	})
	if err != nil {
		return nil, &os.PathError{Op: "open physical directory", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}
