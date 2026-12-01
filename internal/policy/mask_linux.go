package policy

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// MaskReadPaths runs after entering the workload root in a private mount namespace.
// Descriptor targets keep a concurrently renamed entry from redirecting a mount onto the host.
func MaskReadPaths(denied []string, workspaceAt string) error {
	if len(denied) == 0 {
		return nil
	}
	root, err := unix.Open("/", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(root)
	var masked Policy
	for _, name := range denied {
		if !masked.PermitsRead(name) {
			continue
		}
		targets := []string{name}
		if workspaceAt != "" && workspaceAt != "/workspace" {
			for _, pair := range [][2]string{{"/workspace", workspaceAt}, {workspaceAt, "/workspace"}} {
				if name == pair[0] || strings.HasPrefix(name, pair[0]+"/") {
					targets = append(targets, path.Join(pair[1], strings.TrimPrefix(name, pair[0])))
				}
			}
		}
		for _, target := range targets {
			if err := mask(root, target); err != nil {
				return fmt.Errorf("enforce deny_read %q: %w", target, err)
			}
		}
		masked.DenyRead = append(masked.DenyRead, targets...)
	}
	return nil
}
func mask(root int, name string) error {
	fd, err := unix.Openat2(root, name, &unix.OpenHow{Flags: unix.O_PATH | unix.O_CLOEXEC, Resolve: unix.RESOLVE_IN_ROOT | unix.RESOLVE_NO_MAGICLINKS})
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("path must exist to install a Linux mount mask")
		}
		return err
	}
	defer unix.Close(fd)
	dest := "/proc/self/fd/" + strconv.Itoa(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT == unix.S_IFDIR {
		return unix.Mount("tmpfs", dest, "tmpfs", unix.MS_RDONLY|unix.MS_NODEV|unix.MS_NOEXEC|unix.MS_NOSUID, "mode=000,size=4096")
	}
	return unix.Mount("/dev/null", dest, "", unix.MS_BIND, "")
}

// MaskProc hides host-global kernel interfaces when the running kernel exposes them.
func MaskProc() error {
	for _, name := range []string{"/proc/acpi", "/proc/asound", "/proc/kcore", "/proc/keys", "/proc/latency_stats", "/proc/sched_debug", "/proc/scsi", "/proc/timer_list", "/proc/timer_stats"} {
		if _, err := os.Lstat(name); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := MaskReadPaths([]string{name}, ""); err != nil {
			return err
		}
	}
	return nil
}
