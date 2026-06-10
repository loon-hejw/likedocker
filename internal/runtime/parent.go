package runtime

import (
	"os"
	"os/exec"
	"syscall"
)

// initSentinel is the hidden first argument that tells a re-exec'd process
// it is running as the in-container init, not as the normal CLI.
const initSentinel = "__init"

// ContainerSpec describes what to run inside the new namespaces.
type ContainerSpec struct {
	Hostname string
	Args     []string // user command + args, e.g. ["/bin/sh", "-c", "echo hi"]
}

// buildInitCommand constructs the command that re-executes this binary
// in a fresh set of namespaces. It does NOT start the process.
func buildInitCommand(spec ContainerSpec) *exec.Cmd {
	// Re-exec ourselves: /proc/self/exe __init <user args...>
	args := append([]string{initSentinel}, spec.Args...)
	cmd := exec.Command("/proc/self/exe", args...)

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	// Pass the hostname to the child via an environment variable so the
	// __init path can read it without re-parsing argv.
	cmd.Env = append(os.Environ(), "LIKEDOCKER_HOSTNAME="+spec.Hostname)

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUTS | // hostname isolation
			syscall.CLONE_NEWPID | // PID isolation (child becomes PID 1)
			syscall.CLONE_NEWNS, // mount namespace isolation
	}

	return cmd
}

// Run launches the container: re-execs into new namespaces, waits for the
// in-container process to exit, and returns its exit error (if any).
func Run(spec ContainerSpec) error {
	cmd := buildInitCommand(spec)
	return cmd.Run()
}
