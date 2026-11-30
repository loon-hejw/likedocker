//go:build linux

package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/hejw/likedocker/internal/cgroups"
	"github.com/hejw/likedocker/internal/image"
	"github.com/hejw/likedocker/internal/network"
	"github.com/hejw/likedocker/internal/state"
)

// Set the namespace flags at construction so every init command is isolated.
func setInitNamespaces(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUTS | syscall.CLONE_NEWPID | syscall.CLONE_NEWNS | syscall.CLONE_NEWNET,
	}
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
