package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// pivotRoot makes newRoot the root of the current mount namespace and detaches
// the old root, preventing the container from escaping to the host filesystem.
func pivotRoot(newRoot string) error {
	// pivot_root requires new_root to be a mount point. Bind-mount it onto
	// itself to guarantee that.
	if err := syscall.Mount(newRoot, newRoot, "", syscall.MS_BIND|syscall.MS_REC, ""); err != nil {
		return fmt.Errorf("bind mount new root: %w", err)
	}

	putOld := filepath.Join(newRoot, ".pivot_old")
	if err := os.MkdirAll(putOld, 0700); err != nil {
		return fmt.Errorf("create put_old dir: %w", err)
	}

	if err := syscall.PivotRoot(newRoot, putOld); err != nil {
		return fmt.Errorf("pivot_root: %w", err)
	}

	// "/" is now newRoot. Move there before touching the old root.
	if err := syscall.Chdir("/"); err != nil {
		return fmt.Errorf("chdir to new root: %w", err)
	}

	// Detach and remove the old root mountpoint.
	oldRoot := "/.pivot_old"
	if err := syscall.Unmount(oldRoot, syscall.MNT_DETACH); err != nil {
		return fmt.Errorf("unmount old root: %w", err)
	}
	if err := os.Remove(oldRoot); err != nil {
		return fmt.Errorf("remove old root dir: %w", err)
	}
	return nil
}

// mountContainerFilesystems mounts /proc and /sys inside the new root so that
// process and system info reflect the container's namespaces.
func mountContainerFilesystems() error {
	if err := os.MkdirAll("/proc", 0555); err != nil {
		return fmt.Errorf("mkdir /proc: %w", err)
	}
	if err := syscall.Mount("proc", "/proc", "proc", 0, ""); err != nil {
		return fmt.Errorf("mount /proc: %w", err)
	}
	if err := os.MkdirAll("/sys", 0555); err != nil {
		return fmt.Errorf("mkdir /sys: %w", err)
	}
	if err := syscall.Mount("sysfs", "/sys", "sysfs", 0, ""); err != nil {
		return fmt.Errorf("mount /sys: %w", err)
	}
	return nil
}
