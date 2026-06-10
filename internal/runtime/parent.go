package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/hejw/likedocker/internal/cgroups"
	"github.com/hejw/likedocker/internal/image"
)

// initSentinel is the hidden first argument that tells a re-exec'd process
// it is running as the in-container init, not as the normal CLI.
const initSentinel = "__init"

// ContainerSpec describes what to run inside the new namespaces.
type ContainerSpec struct {
	Hostname string
	Image    string   // image ref "name:tag"; empty means use the host rootfs (M1 behavior)
	Memory   string   // memory limit like "256m"; empty means no limit
	CPU      string   // cpu limit like "0.5" or "50%"; empty means no limit
	Args     []string // user command + args, e.g. ["/bin/sh", "-c", "echo hi"]
}

// envSyncWait, when set on the child, tells InitMain to block on fd 3 until the
// parent has placed it into its cgroup.
const envSyncWait = "LIKEDOCKER_SYNC_WAIT"

// buildInitCommand constructs the command that re-executes this binary in a
// fresh set of namespaces. If rootfs is non-empty it is passed via
// LIKEDOCKER_ROOTFS. If syncRead is non-nil it is handed to the child as fd 3
// and the child is told (via envSyncWait) to block on it until the parent
// signals. It does NOT start the process.
func buildInitCommand(spec ContainerSpec, rootfs string, syncRead *os.File) *exec.Cmd {
	args := append([]string{initSentinel}, spec.Args...)
	cmd := exec.Command("/proc/self/exe", args...)

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	env := append(os.Environ(), "LIKEDOCKER_HOSTNAME="+spec.Hostname)
	if rootfs != "" {
		env = append(env, "LIKEDOCKER_ROOTFS="+rootfs)
	}
	if syncRead != nil {
		// The child inherits ExtraFiles starting at fd 3.
		cmd.ExtraFiles = []*os.File{syncRead}
		env = append(env, envSyncWait+"=1")
	}
	cmd.Env = env

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUTS |
			syscall.CLONE_NEWPID |
			syscall.CLONE_NEWNS,
	}

	return cmd
}

// Run launches the container: prepares an overlay rootfs (if an image is set)
// and a cgroup (if limits are set), re-execs into new namespaces, applies the
// cgroup to the child before it execs the user command, waits for it to exit,
// and cleans up.
func Run(spec ContainerSpec) error {
	id, err := newContainerID()
	if err != nil {
		return err
	}

	var rootfs string
	if spec.Image != "" {
		merged, cleanup, err := prepareRootfs(image.DefaultStore(), spec.Image, id)
		if err != nil {
			return err
		}
		defer cleanup()
		rootfs = merged
	}

	// Set up a cgroup only if limits were requested.
	var cg *cgroups.Cgroup
	var syncRead, syncWrite *os.File
	if spec.Memory != "" || spec.CPU != "" {
		cg, err = cgroups.New(id)
		if err != nil {
			return err
		}
		defer cg.Delete()
		if spec.Memory != "" {
			if err := cg.SetMemory(spec.Memory); err != nil {
				return err
			}
		}
		if spec.CPU != "" {
			if err := cg.SetCPU(spec.CPU); err != nil {
				return err
			}
		}
		syncRead, syncWrite, err = os.Pipe()
		if err != nil {
			return fmt.Errorf("create sync pipe: %w", err)
		}
		defer syncRead.Close()
		defer syncWrite.Close()
	}

	cmd := buildInitCommand(spec, rootfs, syncRead)
	if err := cmd.Start(); err != nil {
		return err
	}

	if cg != nil {
		// Child is blocked on fd 3. Add it to the cgroup, then release it.
		if err := cg.AddProcess(cmd.Process.Pid); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait() // reap the killed child so it doesn't linger as a zombie
			return err
		}
		if _, err := syncWrite.Write([]byte{1}); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait() // reap the killed child so it doesn't linger as a zombie
			return fmt.Errorf("signal child to proceed: %w", err)
		}
	}

	return cmd.Wait()
}
