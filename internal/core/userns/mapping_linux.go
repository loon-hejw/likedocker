package userns

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

const MappingHelper = "__service_volume_mapping"

func HoldMapping() error {
	_, err := io.Copy(io.Discard, os.Stdin)
	return err
}

// Mapping opens a namespace for MOUNT_ATTR_IDMAP. Only the pinned namespace
// outlives the helper, including when the caller's mount fails.
func Mapping(uids, gids []syscall.SysProcIDMap, uid, gid uint32) (*os.File, error) {
	rd, wr, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer rd.Close()
	defer wr.Close()
	cmd := exec.Command("/proc/self/exe", MappingHelper)
	cmd.Stdin = rd
	cmd.Env = []string{}
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWUSER, UidMappings: uids, GidMappings: gids,
		GidMappingsEnableSetgroups: false, Credential: &syscall.Credential{Uid: uid, Gid: gid, NoSetGroups: true}, Pdeathsig: syscall.SIGKILL}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	ns, err := os.Open(fmt.Sprintf("/proc/%d/ns/user", cmd.Process.Pid))
	wr.Close()
	if err = errors.Join(err, cmd.Wait()); err != nil {
		if ns != nil {
			ns.Close()
		}
		return nil, err
	}
	return ns, nil
}

func SandboxMap(owner int) []syscall.SysProcIDMap {
	return []syscall.SysProcIDMap{
		{ContainerID: 0, HostID: ImageBase, Size: TaskUID},
		{ContainerID: TaskUID, HostID: owner, Size: 1},
		{ContainerID: TaskUID + 1, HostID: ImageBase + TaskUID + 1, Size: ImageCount - TaskUID - 1},
	}
}
