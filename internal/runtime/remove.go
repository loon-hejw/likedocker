//go:build linux

package runtime

import (
	"fmt"
	"path/filepath"
	"syscall"
	"time"

	"github.com/hejw/likedocker/internal/cgroups"
	"github.com/hejw/likedocker/internal/network"
	"github.com/hejw/likedocker/internal/state"
)

// RemoveContainer tears down a container: refuses if still running (unless
// force), unmounts its overlay rootfs, deletes its cgroup, and removes its
// on-disk directory and metadata. This is where the cleanup that earlier
// milestones did at Run-exit now happens.
func RemoveContainer(st *state.Store, id string, force bool) error {
	c, err := st.Load(id)
	if err != nil {
		return err
	}

	if err := st.Reconcile(c); err != nil {
		return err
	}
	if c.Status == state.StatusRunning && !force {
		return fmt.Errorf("container %q is running; stop it first or use --force", id)
	}
	if c.Status == state.StatusRunning && force {
		_ = syscall.Kill(c.PID, syscall.SIGKILL)
		// SIGKILL is asynchronous: the kernel needs a moment to reap the
		// process. We must wait for it to die before deleting the cgroup,
		// because cgroup v2 refuses to remove a directory that still has
		// member processes (EBUSY). Skipping this wait would leak an orphan
		// cgroup dir under /sys/fs/cgroup/likedocker, since st.Remove below
		// then drops the metadata that points to it.
		waitForExit(c.PID, time.Second)
	}

	// Unmount the overlay merged dir if a rootfs was prepared.
	if c.Rootfs != "" {
		_ = syscall.Unmount(c.Rootfs, syscall.MNT_DETACH)
	} else {
		merged := filepath.Join(st.Root, "containers", id, "merged")
		_ = syscall.Unmount(merged, syscall.MNT_DETACH)
	}

	// Delete the cgroup if one was created.
	if c.CgroupID != "" {
		cg := cgroups.FromID(c.CgroupID)
		_ = cg.Delete()
	}

	// Tear down networking: remove port mappings, delete the veth, free the IP.
	ports := make([]network.PortMapping, len(c.Ports))
	for i, p := range c.Ports {
		ports[i] = network.PortMapping{Host: p.Host, Container: p.Container}
	}
	network.Teardown(st.Root, id, c.HostVeth, c.IP, ports)

	// Remove the container directory (config.json, upper/work/merged, logs).
	if err := st.Remove(id); err != nil {
		return err
	}
	return nil
}

// waitForExit polls until the process with the given pid is gone or the
// timeout elapses. It is used after SIGKILL so that the cgroup can be deleted
// once its last member process has been reaped.
func waitForExit(pid int, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, syscall.Signal(0)); err == syscall.ESRCH {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}
