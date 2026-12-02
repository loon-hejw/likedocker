package runtime

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/hejw/likedocker/internal/core/storage"
	"github.com/hejw/likedocker/internal/core/userns"
	"golang.org/x/sys/unix"
)

// Allocate from the service's delegated ranges, shared by every local state root.
// A root-owned reservation survives restarts alongside its container directory.
type serviceIDs struct{ UID, GID int }

func subBlocks(path string) ([]int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var blocks []int
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(strings.TrimSpace(sc.Text()), ":")
		if len(parts) != 3 || (parts[0] != "root" && parts[0] != "0" && parts[0] != "likedocker") {
			continue
		}
		start, e := strconv.ParseUint(parts[1], 10, 32)
		count, e2 := strconv.ParseUint(parts[2], 10, 32)
		if e != nil || e2 != nil || start+count > 1<<32-1 {
			return nil, fmt.Errorf("invalid delegated range in %s", path)
		}
		for base := start; base+userns.ImageCount <= start+count; base += userns.ImageCount {
			if base >= 65536 && (base+userns.ImageCount <= userns.ImageBase || base >= userns.ImageBase+userns.ImageCount) {
				blocks = append(blocks, int(base))
			}
		}
	}
	return blocks, sc.Err()
}

func allocateServiceIDs(container string) (serviceIDs, error) {
	var ids serviceIDs
	dir, err := filepath.EvalSymlinks(container)
	if err != nil {
		return ids, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return ids, err
	}
	return reserveIDs(dir)
}

const volumeReservation = "@named-volumes-v2"

func reserveIDs(dir string) (serviceIDs, error) {
	var ids serviceIDs
	if err := storage.PrivateStateRoot(storage.DefaultRoot); err != nil {
		return ids, err
	}
	state := filepath.Join(storage.DefaultRoot, "service-subids")
	guard, err := storage.Lock(filepath.Join(state, "lock"), false, 0700)
	if err != nil {
		return ids, err
	}
	defer guard.Close()
	leases := map[string]serviceIDs{}
	db := filepath.Join(state, "reservations.json")
	if err = storage.ReadJSON(db, &leases); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ids, err
	}
	if prior, ok := leases[dir]; ok {
		return prior, nil
	}
	usedUID, usedGID := map[int]bool{}, map[int]bool{}
	for name, r := range leases {
		if name != volumeReservation {
			if _, err := os.Stat(name); errors.Is(err, os.ErrNotExist) {
				delete(leases, name)
				continue
			}
		}
		usedUID[r.UID], usedGID[r.GID] = true, true
	}
	next := func(path string, used map[int]bool) (int, error) {
		blocks, e := subBlocks(path)
		if e != nil {
			return 0, e
		}
		for _, v := range blocks {
			overlap := false
			for base := range used {
				if v < base+userns.ImageCount && base < v+userns.ImageCount {
					overlap = true
					break
				}
			}
			if !overlap {
				return v, nil
			}
		}
		return 0, fmt.Errorf("no free %d-ID block delegated to root or likedocker in %s", userns.ImageCount, path)
	}
	if ids.UID, err = next("/etc/subuid", usedUID); err != nil {
		return ids, err
	}
	if ids.GID, err = next("/etc/subgid", usedGID); err != nil {
		return ids, err
	}
	leases[dir] = ids
	return ids, storage.WriteJSON(db, leases, 0700, 0600)
}

func serviceMap(base int) []syscall.SysProcIDMap {
	return []syscall.SysProcIDMap{{ContainerID: 0, HostID: base, Size: userns.ImageCount}}
}

func serviceMapping() (serviceIDs, error) {
	var ids serviceIDs
	var err error
	if ids.UID, err = strconv.Atoi(os.Getenv("LIKEDOCKER_SERVICE_SUBUID")); err != nil {
		return ids, err
	}
	if ids.GID, err = strconv.Atoi(os.Getenv("LIKEDOCKER_SERVICE_SUBGID")); err != nil {
		return ids, err
	}
	if ids.UID < 65536 || ids.GID < 65536 {
		return ids, errors.New("missing service subordinate IDs")
	}
	return ids, nil
}

// A trusted child creates the user namespace used to present canonical volume
// owners through the same UID and GID mapping as the service.
const MappingHelper = "__service_volume_mapping"

func HoldMapping() error {
	_, err := io.Copy(io.Discard, os.Stdin)
	return err
}

func volumeUserNS(ids, backing serviceIDs) (*os.File, error) {
	rd, wr, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer rd.Close()
	defer wr.Close()
	cmd := exec.Command("/proc/self/exe", MappingHelper)
	cmd.Stdin = rd
	cmd.Env = []string{}
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: unix.CLONE_NEWUSER, UidMappings: []syscall.SysProcIDMap{{ContainerID: backing.UID, HostID: ids.UID, Size: userns.ImageCount}}, GidMappings: []syscall.SysProcIDMap{{ContainerID: backing.GID, HostID: ids.GID, Size: userns.ImageCount}}, GidMappingsEnableSetgroups: false, Credential: &syscall.Credential{Uid: uint32(backing.UID), Gid: uint32(backing.GID), Groups: []uint32{}, NoSetGroups: true}, Pdeathsig: syscall.SIGKILL}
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

func bindMappedVolume(source string, target, ns *os.File) error {
	fd, err := unix.Open(source, unix.O_PATH|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	tree, err := unix.OpenTree(fd, "", unix.AT_EMPTY_PATH|unix.AT_SYMLINK_NOFOLLOW|unix.OPEN_TREE_CLONE|unix.OPEN_TREE_CLOEXEC)
	if err != nil {
		return err
	}
	defer unix.Close(tree)
	var backing unix.Stat_t
	if err := unix.Fstat(tree, &backing); err != nil {
		return err
	}
	if backing.Mode&unix.S_IFMT != unix.S_IFDIR {
		return fmt.Errorf("named volume %s must be a directory", source)
	}
	if backing.Uid < 65536 || backing.Gid < 65536 {
		return fmt.Errorf("named volume %s has legacy service ownership; migrate its owners before use with subordinate IDs", source)
	}
	attr := unix.MountAttr{Attr_set: unix.MOUNT_ATTR_IDMAP | unix.MOUNT_ATTR_NOSUID | unix.MOUNT_ATTR_NODEV, Userns_fd: uint64(ns.Fd())}
	if err = unix.MountSetattr(tree, "", unix.AT_EMPTY_PATH, &attr); err != nil {
		return fmt.Errorf("map named volume owners: %w", err)
	}
	return unix.MoveMount(tree, "", int(target.Fd()), "", unix.MOVE_MOUNT_F_EMPTY_PATH|unix.MOVE_MOUNT_T_EMPTY_PATH)
}
