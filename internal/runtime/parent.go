package runtime

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/hejw/likedocker/internal/cgroups"
	"github.com/hejw/likedocker/internal/image"
	"github.com/hejw/likedocker/internal/network"
	"github.com/hejw/likedocker/internal/state"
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

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUTS |
			syscall.CLONE_NEWPID |
			syscall.CLONE_NEWNS |
			syscall.CLONE_NEWNET, // isolated network namespace
	}

	return cmd
}

// Run creates a container: prepares rootfs (if an image is set) and a cgroup
// (if limits are set), records metadata to disk, launches it, and either waits
// (foreground) or detaches (background). It returns the container id. Cleanup
// of rootfs/cgroup is deferred to `rm`, not done here — the container persists.
func Run(spec ContainerSpec) (string, error) {
	st := state.DefaultStore()

	id, err := newContainerID()
	if err != nil {
		return "", err
	}
	name := spec.Name
	if name == "" {
		name = id
	}

	var rootfs string
	if spec.Image != "" {
		merged, manifest, _, err := prepareRootfs(image.DefaultStore(), spec.Image, id)
		if err != nil {
			return "", err
		}
		// NOTE: do not call the cleanup func here; `rm` unmounts/removes later.
		rootfs = merged

		// Apply the image's OCI config: env (provides PATH etc), working dir, and
		// — when the user gave no command — the image's entrypoint+cmd as default.
		spec.ImageEnv = manifest.Env
		if spec.WorkingDir == "" {
			spec.WorkingDir = manifest.WorkingDir
		}
		if len(spec.Args) == 0 {
			spec.Args = append(append([]string{}, manifest.Entrypoint...), manifest.Cmd...)
		}

		if spec.NetworkMode != network.ModeNone {
			if err := writeResolvConf(merged); err != nil {
				fmt.Fprintf(os.Stderr, "likedocker: warning: write resolv.conf: %v\n", err)
			}
		}
	}

	if len(spec.Args) == 0 {
		return "", fmt.Errorf("no command to run: image %q has no entrypoint or cmd; specify a command", spec.Image)
	}

	var cg *cgroups.Cgroup
	hasLimits := spec.Memory != "" || spec.CPU != ""
	if hasLimits {
		cg, err = cgroups.New(id)
		if err != nil {
			return "", err
		}
		if spec.Memory != "" {
			if err := cg.SetMemory(spec.Memory); err != nil {
				return "", err
			}
		}
		if spec.CPU != "" {
			if err := cg.SetCPU(spec.CPU); err != nil {
				return "", err
			}
		}
	}

	// Always use a sync pipe in M5: the child must wait for the parent to set
	// up its network namespace before it execs the user command.
	syncRead, syncWrite, err := os.Pipe()
	if err != nil {
		return "", fmt.Errorf("create sync pipe: %w", err)
	}
	defer syncRead.Close()
	defer syncWrite.Close()

	cmd := buildInitCommand(spec, rootfs, syncRead)

	// For background containers, detach into a new session so the container
	// survives this CLI process exiting; redirect output to the log file.
	var logFile *os.File
	if spec.Detach {
		logFile, err = openLogFile(st.Root, id)
		if err != nil {
			return "", err
		}
		cmd.Stdin = nil
		cmd.Stdout = logFile
		cmd.Stderr = logFile
		if cmd.SysProcAttr == nil {
			cmd.SysProcAttr = &syscall.SysProcAttr{}
		}
		cmd.SysProcAttr.Setsid = true
	}

	if err := cmd.Start(); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return "", err
	}

	cgroupID := ""
	if cg != nil {
		cgroupID = id
		if err := cg.AddProcess(cmd.Process.Pid); err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			if logFile != nil {
				logFile.Close()
			}
			return "", err
		}
	}

	// Configure the container's network now that its netns exists (it is
	// blocked on the sync pipe, so its netns is stable).
	mode := spec.NetworkMode
	if mode == "" {
		mode = network.ModeBridge
	}
	netRes, err := network.Setup(st.Root, network.Request{
		ContainerID: id,
		PID:         cmd.Process.Pid,
		Mode:        mode,
		Ports:       spec.Ports,
	})
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if logFile != nil {
			logFile.Close()
		}
		return "", fmt.Errorf("setup network: %w", err)
	}

	if rootfs != "" && spec.NetworkMode != network.ModeNone {
		if err := writeHosts(rootfs, netRes.IP, spec.Hostname); err != nil {
			fmt.Fprintf(os.Stderr, "likedocker: warning: write hosts: %v\n", err)
		}
	}

	// Release the child to exec the user command.
	if _, err := syncWrite.Write([]byte{1}); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if logFile != nil {
			logFile.Close()
		}
		return "", fmt.Errorf("signal child to proceed: %w", err)
	}

	ports := make([]state.PortMapping, len(spec.Ports))
	for i, p := range spec.Ports {
		ports[i] = state.PortMapping{Host: p.Host, Container: p.Container}
	}
	mounts := make([]state.Mount, len(spec.Mounts))
	for i, m := range spec.Mounts {
		mounts[i] = state.Mount{Source: m.Source, Target: m.Target}
	}
	c := &state.Container{
		ID:        id,
		Name:      name,
		Image:     spec.Image,
		Cmd:       spec.Args,
		Status:    state.StatusRunning,
		PID:       cmd.Process.Pid,
		IP:        netRes.IP,
		Ports:     ports,
		Mounts:    mounts,
		CgroupID:  cgroupID,
		Rootfs:    rootfs,
		HostVeth:  netRes.HostVeth,
		CreatedAt: time.Now().UTC(),
	}
	if err := st.Save(c); err != nil {
		return "", err
	}

	if spec.Detach {
		// Background: close our copy of the log file and return immediately.
		// The container keeps running in its own session.
		if logFile != nil {
			logFile.Close()
		}
		return id, nil
	}

	// Foreground: wait for the container to exit, then record the result.
	waitErr := cmd.Wait()
	code := 0
	if waitErr != nil {
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else {
			code = 1
		}
	}
	c.Status = state.StatusExited
	c.ExitCode = &code
	if err := st.Save(c); err != nil {
		return id, err
	}
	return id, nil
}
