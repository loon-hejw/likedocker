// Package diskquota enforces a writable directory's size with XFS project quotas.
package diskquota

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Linux UAPI linux/dqblk_xfs.h. XFS reports limits in 512-byte blocks.
const (
	// FS_IOC_FS{GET,SET}XATTR encode struct fsxattr (28 bytes).
	fsGetXAttr      = 0x801c581f
	fsSetXAttr      = 0x401c5820
	projectQuota    = 2
	getStatus       = (('X'<<8 | 8) << 8) | projectQuota
	getQuota        = (('X'<<8 | 3) << 8) | projectQuota
	setQuota        = (('X'<<8 | 4) << 8) | projectQuota
	projectEnforced = 1 << 5
	blockHardLimit  = 1 << 3
	projectInherit  = 0x00000200
)

type diskQuota struct {
	Version                                          uint8
	Flags                                            uint8
	Fields                                           uint16
	ID                                               uint32
	Hard, Soft, InodeHard, InodeSoft, Blocks, Inodes uint64
	Rest                                             [56]byte
}

type attributes struct {
	Flags, ExtentSize, Extents, Project, CowExtentSize uint32
	Padding                                            [8]byte
}

func quota(fd int, command, id uintptr, data unsafe.Pointer) error {
	_, _, errno := unix.Syscall6(unix.SYS_QUOTACTL_FD, uintptr(fd), command, id, uintptr(data), 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func ioctl(fd int, request uintptr, a *attributes) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), request, uintptr(unsafe.Pointer(a)))
	if errno != 0 {
		return errno
	}
	return nil
}

func supported(f *os.File) error {
	var fs unix.Statfs_t
	if err := unix.Fstatfs(int(f.Fd()), &fs); err != nil {
		return err
	}
	if fs.Type != unix.XFS_SUPER_MAGIC {
		return errors.New("disk_gib requires a local XFS data directory mounted with prjquota")
	}
	var status struct {
		Version, Pad byte
		Flags        uint16
		Rest         [156]byte
	}
	status.Version = 1
	if err := quota(int(f.Fd()), getStatus, 0, unsafe.Pointer(&status)); err != nil {
		return fmt.Errorf("query XFS quota enforcement: %w", err)
	}
	if status.Flags&projectEnforced == 0 {
		return errors.New("XFS project quota enforcement is disabled")
	}
	return nil
}

// Assign sets inheritance and the limit on a newly created, empty directory.
// All allocators sharing this XFS mount serialize ID selection on its root inode.
func Assign(dir string, gib int) error {
	if gib < 1 || gib > 1024 {
		return errors.New("disk_gib must be between 1 and 1024")
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = supported(f); err != nil {
		return err
	}
	var st unix.Stat_t
	fd := int(f.Fd())
	if err = unix.Fstat(fd, &st); err != nil {
		return err
	}
	root := filepath.Clean(dir)
	for {
		parent := filepath.Dir(root)
		var up unix.Stat_t
		if err := unix.Stat(parent, &up); err != nil {
			return err
		}
		if parent == root || up.Dev != st.Dev {
			break
		}
		root = parent
	}
	lock, err := os.Open(root)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return err
	}
	var a attributes
	if err = ioctl(fd, fsGetXAttr, &a); err != nil {
		return err
	}
	id := uint32(st.Ino)
	for {
		if id == 0 {
			id = 1
		}
		var old diskQuota
		err = quota(fd, getQuota, uintptr(id), unsafe.Pointer(&old))
		if errors.Is(err, unix.ENOENT) {
			break
		}
		if err != nil {
			return err
		}
		if old.Hard == 0 && old.Soft == 0 && old.InodeHard == 0 && old.InodeSoft == 0 && old.Blocks == 0 && old.Inodes == 0 {
			break
		}
		id++
	}
	if err := setLimit(fd, id, gib); err != nil {
		return err
	}
	a.Project = id
	a.Flags |= projectInherit
	if err = ioctl(fd, fsSetXAttr, &a); err != nil {
		return errors.Join(err, setLimit(fd, id, 0))
	}
	return nil
}

func setLimit(fd int, id uint32, gib int) error {
	d := diskQuota{Version: 1, Flags: 2, Fields: blockHardLimit, ID: id, Hard: uint64(gib) << 21}
	return quota(fd, setQuota, uintptr(id), unsafe.Pointer(&d))
}

func Supported(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	// The worker configures each project using initial-namespace CAP_SYS_ADMIN.
	var h = unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var data [2]unix.CapUserData
	return supported(f) == nil && unix.Capget(&h, &data[0]) == nil && data[0].Effective&(1<<unix.CAP_SYS_ADMIN) != 0
}

// Remove clears the reservation only after all charged files are removed.
func Remove(dir string, remove func() error) error {
	f, err := os.Open(dir)
	if errors.Is(err, os.ErrNotExist) {
		return remove()
	}
	if err != nil {
		return err
	}
	defer f.Close()
	var a attributes
	if err = ioctl(int(f.Fd()), fsGetXAttr, &a); err != nil {
		return err
	}
	if err = remove(); err != nil {
		return err
	}
	if a.Project == 0 {
		return nil
	}
	return setLimit(int(f.Fd()), a.Project, 0)
}
