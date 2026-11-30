package runtime

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"

	"github.com/hejw/likedocker/internal/network"
	"github.com/hejw/likedocker/internal/volume"
)

// initSentinel is the hidden first argument that tells a re-exec'd process
// it is running as the in-container init, not as the normal CLI.
const initSentinel = "__init"

// ContainerSpec describes what to run inside the new namespaces.
type ContainerSpec struct {
	Hostname    string
	Name        string                // human-friendly container name; empty means use the id
	Image       string                // image ref "name:tag"; empty means use the host rootfs (M1 behavior)
	Memory      string                // memory limit like "256m"; empty means no limit
	CPU         string                // cpu limit like "0.5" or "50%"; empty means no limit
	Detach      bool                  // run in background and return immediately
	NetworkMode string                // "bridge" (default) or "none"
	Ports       []network.PortMapping // host->container port forwards
	Mounts      []volume.Mount        // volume bind mounts
	Args        []string              // user command + args, e.g. ["/bin/sh", "-c", "echo hi"]
	Env         []string              // explicit env overrides (highest precedence), "K=V"
	ImageEnv    []string              // env from the image config (middle precedence), "K=V"
	WorkingDir  string                // working dir inside the container (image WorkingDir or override)
	Entrypoint  []string              // image entrypoint (used by T3 as default command)
	Cmd         []string              // image cmd (used by T3 as default command)
	Stdout      io.Writer             // foreground stdout; nil uses os.Stdout
	Stderr      io.Writer             // foreground stderr; nil uses os.Stderr
	Privileged  bool                  // mount cgroup2 in the container (enables nested likedocker with --memory/--cpu)
}

// envSyncWait, when set on the child, tells InitMain to block on fd 3 until the
// parent has placed it into its cgroup.
const envSyncWait = "LIKEDOCKER_SYNC_WAIT"

// buildInitCommand prepares the re-exec command, including its namespaces,
// environment and I/O. It does not start the child.
func buildInitCommand(spec ContainerSpec, rootfs string, syncRead *os.File) *exec.Cmd {
	args := append([]string{initSentinel}, spec.Args...)
	cmd := exec.Command("/proc/self/exe", args...)
	setInitNamespaces(cmd)

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if spec.Stdout != nil {
		cmd.Stdout = spec.Stdout
	}
	if spec.Stderr != nil {
		cmd.Stderr = spec.Stderr
	}

	env := append(os.Environ(), "LIKEDOCKER_HOSTNAME="+spec.Hostname)
	if rootfs != "" {
		env = append(env, "LIKEDOCKER_ROOTFS="+rootfs)
	}
	if len(spec.Mounts) > 0 {
		// Mounts is []volume.Mount with only string fields, so Marshal cannot
		// fail; ignore the error rather than silently dropping the mounts.
		data, _ := json.Marshal(spec.Mounts)
		env = append(env, "LIKEDOCKER_MOUNTS="+string(data))
	}
	if len(spec.ImageEnv) > 0 {
		data, _ := json.Marshal(spec.ImageEnv)
		env = append(env, "LIKEDOCKER_IMAGE_ENV="+string(data))
	}
	if len(spec.Env) > 0 {
		data, _ := json.Marshal(spec.Env)
		env = append(env, "LIKEDOCKER_EXPLICIT_ENV="+string(data))
	}
	if spec.WorkingDir != "" {
		env = append(env, "LIKEDOCKER_WORKDIR="+spec.WorkingDir)
	}
	if spec.Privileged {
		env = append(env, "LIKEDOCKER_PRIVILEGED=1")
	}
	if syncRead != nil {
		// The child inherits ExtraFiles starting at fd 3.
		cmd.ExtraFiles = []*os.File{syncRead}
		env = append(env, envSyncWait+"=1")
	}
	cmd.Env = env

	return cmd
}
