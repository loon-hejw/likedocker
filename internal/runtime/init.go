package runtime

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// IsInitProcess reports whether this process was re-exec'd as the in-container
// init (i.e. argv[1] == "__init").
func IsInitProcess(argv []string) bool {
	return len(argv) >= 2 && argv[1] == initSentinel
}

// parseInitArgs extracts the user command (and its args) from the re-exec'd
// argv: everything after the "__init" sentinel.
func parseInitArgs(argv []string) ([]string, error) {
	if len(argv) < 3 {
		return nil, errors.New("no command specified for container init")
	}
	return argv[2:], nil
}

// InitMain is the entrypoint executed inside the new namespaces. It sets up
// the container environment and then exec's the user command, replacing this
// process so the user command becomes PID 1 in the new PID namespace.
func InitMain() error {
	userArgs, err := parseInitArgs(os.Args)
	if err != nil {
		return err
	}

	// 1. Set hostname (UTS namespace is already isolated by the parent).
	//    Empty value means "no hostname requested" — skip rather than
	//    calling sethostname("").
	if hn := os.Getenv("LIKEDOCKER_HOSTNAME"); hn != "" {
		if err := syscall.Sethostname([]byte(hn)); err != nil {
			return fmt.Errorf("set hostname: %w", err)
		}
	}

	// 2. Make mount propagation private so our mounts don't leak to the host.
	//    Equivalent to: mount --make-rprivate /
	if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
		return fmt.Errorf("make mount propagation private: %w", err)
	}

	// 3. Switch to the container's own rootfs if one was prepared. With a
	//    rootfs we pivot_root into it and mount /proc + /sys inside. Without
	//    one (no --image), fall back to M1 behavior: stay on the host rootfs
	//    and just mount a fresh /proc. (pivot_root requires the root mount to
	//    be non-shared, which step 2's make-rprivate already ensured.)
	if rootfs := os.Getenv("LIKEDOCKER_ROOTFS"); rootfs != "" {
		if err := pivotRoot(rootfs); err != nil {
			return fmt.Errorf("pivot root: %w", err)
		}
		if err := mountContainerFilesystems(); err != nil {
			return fmt.Errorf("mount container filesystems: %w", err)
		}
	} else {
		if err := syscall.Mount("proc", "/proc", "proc", 0, ""); err != nil {
			return fmt.Errorf("mount /proc: %w", err)
		}
	}

	// 4. If the parent is putting us into a cgroup, block until it signals
	//    that it has done so. The read end of the sync pipe is fd 3 (passed
	//    via ExtraFiles). This guarantees the user command runs already
	//    constrained.
	if os.Getenv(envSyncWait) != "" {
		syncPipe := os.NewFile(3, "likedocker-sync")
		if syncPipe != nil {
			buf := make([]byte, 1)
			_, _ = syncPipe.Read(buf)
			syncPipe.Close()
		}
	}

	// 5. Resolve the user command against PATH and exec it, replacing this
	//    process image. After this call, the user command IS PID 1.
	binary, err := exec.LookPath(userArgs[0])
	if err != nil {
		return fmt.Errorf("look up command %q: %w", userArgs[0], err)
	}
	return syscall.Exec(binary, userArgs, os.Environ())
}
