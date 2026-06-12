package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/hejw/likedocker/internal/volume"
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

	// 3. Bind-mount volumes, then switch to the container's own rootfs. Volume
	//    bind mounts happen in this (private) mount namespace BEFORE pivot_root:
	//    each volume is bound to <rootfs>/<target> so it appears at /<target>
	//    after the pivot. Without a rootfs (no --image) we bind directly at the
	//    target on the current root.
	rootfs := os.Getenv("LIKEDOCKER_ROOTFS")
	mounts, err := parseMountsEnv()
	if err != nil {
		return err
	}
	if err := bindVolumes(rootfs, mounts); err != nil {
		return err
	}

	if rootfs != "" {
		if err := pivotRoot(rootfs); err != nil {
			return fmt.Errorf("pivot root: %w", err)
		}
		if err := mountContainerFilesystems(); err != nil {
			return fmt.Errorf("mount container filesystems: %w", err)
		}
		if err := makeDevNodes(); err != nil {
			return fmt.Errorf("create device nodes: %w", err)
		}
	} else {
		if err := syscall.Mount("proc", "/proc", "proc", 0, ""); err != nil {
			return fmt.Errorf("mount /proc: %w", err)
		}
	}

	if err := maybeMountCgroup2(); err != nil {
		return fmt.Errorf("mount cgroup2: %w", err)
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
	finalEnv := mergeEnv(os.Environ(),
		decodeEnvJSON(os.Getenv("LIKEDOCKER_IMAGE_ENV")),
		decodeEnvJSON(os.Getenv("LIKEDOCKER_EXPLICIT_ENV")))

	// Resolve the user binary against the MERGED PATH (the image PATH must win,
	// e.g. golang's /usr/local/go/bin), so set the process PATH before LookPath.
	for _, kv := range finalEnv {
		if strings.HasPrefix(kv, "PATH=") {
			os.Setenv("PATH", kv[len("PATH="):])
			break
		}
	}

	// Apply the working directory if the image/spec requested one. A failure
	// here is non-fatal (shell scripts may `cd` themselves).
	if wd := os.Getenv("LIKEDOCKER_WORKDIR"); wd != "" {
		if err := os.Chdir(wd); err != nil {
			fmt.Fprintf(os.Stderr, "likedocker: warning: chdir %q: %v\n", wd, err)
		}
	}

	binary, err := exec.LookPath(userArgs[0])
	if err != nil {
		return fmt.Errorf("look up command %q: %w", userArgs[0], err)
	}
	return syscall.Exec(binary, userArgs, finalEnv)
}

// mergeEnv layers environment slices ("K=V") with later layers overriding
// earlier ones by key, preserving first-seen order. Any LIKEDOCKER_-prefixed
// variable is dropped so likedocker's internal control vars never leak into the
// user process. Precedence (low to high) is the order the layers are passed:
// host < image < explicit.
func mergeEnv(layers ...[]string) []string {
	idx := map[string]int{}
	var vals []string
	for _, layer := range layers {
		for _, kv := range layer {
			eq := strings.IndexByte(kv, '=')
			if eq < 0 {
				continue
			}
			k := kv[:eq]
			if strings.HasPrefix(k, "LIKEDOCKER_") {
				continue
			}
			if i, ok := idx[k]; ok {
				vals[i] = kv
			} else {
				idx[k] = len(vals)
				vals = append(vals, kv)
			}
		}
	}
	return vals
}

// decodeEnvJSON decodes a JSON array of "K=V" strings; empty/invalid -> nil.
func decodeEnvJSON(s string) []string {
	if s == "" {
		return nil
	}
	var v []string
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil
	}
	return v
}

// parseMountsEnv decodes the LIKEDOCKER_MOUNTS env var (a JSON array of volume
// mounts) passed by the parent. An empty/unset value means no volumes.
func parseMountsEnv() ([]volume.Mount, error) {
	raw := os.Getenv("LIKEDOCKER_MOUNTS")
	if raw == "" {
		return nil, nil
	}
	var mounts []volume.Mount
	if err := json.Unmarshal([]byte(raw), &mounts); err != nil {
		return nil, fmt.Errorf("parse mounts: %w", err)
	}
	return mounts, nil
}

// bindVolumes bind-mounts each volume's source onto its target. When rootfs is
// non-empty the target is resolved under the rootfs (so it lands at /<target>
// after pivot_root); otherwise it is bound at the target on the current root.
func bindVolumes(rootfs string, mounts []volume.Mount) error {
	for _, m := range mounts {
		target := m.Target
		if rootfs != "" {
			target = filepath.Join(rootfs, m.Target)
		}
		if err := os.MkdirAll(target, 0755); err != nil {
			return fmt.Errorf("create mount target %s: %w", target, err)
		}
		if err := syscall.Mount(m.Source, target, "", syscall.MS_BIND|syscall.MS_REC, ""); err != nil {
			return fmt.Errorf("bind mount %s -> %s: %w", m.Source, target, err)
		}
	}
	return nil
}
