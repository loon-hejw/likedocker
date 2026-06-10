package runtime

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/hejw/likedocker/internal/image"
)

// initSentinel is the hidden first argument that tells a re-exec'd process
// it is running as the in-container init, not as the normal CLI.
const initSentinel = "__init"

// ContainerSpec describes what to run inside the new namespaces.
type ContainerSpec struct {
	Hostname string
	Image    string   // image ref "name:tag"; empty means use the host rootfs (M1 behavior)
	Args     []string // user command + args, e.g. ["/bin/sh", "-c", "echo hi"]
}

// buildInitCommand constructs the command that re-executes this binary
// in a fresh set of namespaces. If rootfs is non-empty, it is passed to the
// child via LIKEDOCKER_ROOTFS so the child pivot_roots into it. It does NOT
// start the process.
func buildInitCommand(spec ContainerSpec, rootfs string) *exec.Cmd {
	// Re-exec ourselves: /proc/self/exe __init <user args...>
	args := append([]string{initSentinel}, spec.Args...)
	cmd := exec.Command("/proc/self/exe", args...)

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	// Pass the hostname (and optionally the rootfs) to the child via env so the
	// __init path can read them without re-parsing argv.
	env := append(os.Environ(), "LIKEDOCKER_HOSTNAME="+spec.Hostname)
	if rootfs != "" {
		env = append(env, "LIKEDOCKER_ROOTFS="+rootfs)
	}
	cmd.Env = env

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUTS | // hostname isolation
			syscall.CLONE_NEWPID | // PID isolation (child becomes PID 1)
			syscall.CLONE_NEWNS, // mount namespace isolation
	}

	return cmd
}

// Run launches the container: optionally prepares an overlay rootfs from the
// image, re-execs into new namespaces, waits for the in-container process to
// exit, and cleans up the rootfs.
func Run(spec ContainerSpec) error {
	var rootfs string
	if spec.Image != "" {
		id, err := newContainerID()
		if err != nil {
			return err
		}
		merged, cleanup, err := prepareRootfs(image.DefaultStore(), spec.Image, id)
		if err != nil {
			return err
		}
		defer cleanup()
		rootfs = merged
	}

	cmd := buildInitCommand(spec, rootfs)
	return cmd.Run()
}
