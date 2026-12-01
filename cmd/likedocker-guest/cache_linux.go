package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hejw/likedocker/internal/cachemount"
	"github.com/hejw/likedocker/internal/core/filetree"
	"github.com/hejw/likedocker/internal/rpc"
	"golang.org/x/sys/unix"
)

const guestCacheBase = "/run/likedocker-dependency-cache"

// Only the guest agent can traverse the lease parent. Archive helpers enter the
// one granted directory via fd 3 after switching to the workload uid.
func cacheHelper(op string) error {
	if os.Geteuid() != userID {
		return errors.New("expected sandbox identity")
	}
	if err := unix.Fchdir(3); err != nil {
		return err
	}
	if op == "export" {
		return filetree.PackLimited(os.Stdout, ".", cachemount.Format, nil, cachemount.MaxEntryBytes)
	}
	limit, err := strconv.ParseInt(op, 10, 64)
	if err != nil || limit <= 0 || limit > cachemount.MaxEntryBytes {
		return errors.New("invalid cache size")
	}
	return filetree.UnpackLimited(os.Stdin, ".", cachemount.Format, limit)
}

func guestCacheTransfer(w http.ResponseWriter, r *http.Request) {
	lease, tool, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, rpc.GuestCachePath), "/")
	c := rpc.GuestCache{Lease: lease, Tool: tool}
	if !ok || !c.Valid() {
		http.NotFound(w, r)
		return
	}
	var st unix.Statfs_t
	if err := unix.Statfs(guestCacheBase, &st); err != nil || st.Type != unix.EXT4_SUPER_MAGIC {
		http.Error(w, "dependency cache disk unavailable", http.StatusServiceUnavailable)
		return
	}
	parent := filepath.Join(guestCacheBase, lease)
	dest := filepath.Join(parent, tool)
	if r.Method == http.MethodDelete {
		if err := filetree.RemoveTree(dest); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		_ = os.Remove(parent) // Sibling tools can still be mounted.
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPut && r.Method != http.MethodGet {
		http.Error(w, "expected PUT, GET or DELETE", 405)
		return
	}
	op := "export"
	if r.Method == http.MethodPut {
		op = r.Header.Get(rpc.StageLimitHeader)
		limit, err := strconv.ParseInt(op, 10, 64)
		if err != nil || limit <= 0 || limit > cachemount.MaxEntryBytes {
			http.Error(w, "invalid cache limit", 400)
			return
		}
		if err = os.MkdirAll(parent, 0700); err == nil {
			err = os.Mkdir(dest, 0700)
		}
		if err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		if err = os.Chown(dest, userID, userID); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
	}
	dir, err := os.Open(dest)
	if err != nil {
		http.Error(w, err.Error(), 404)
		return
	}
	defer dir.Close()
	cmd := exec.CommandContext(r.Context(), "/proc/self/exe", "dependency-cache", op)
	asUser(cmd)
	cmd.ExtraFiles = []*os.File{dir}
	cmd.Stderr = os.Stderr
	if r.Method == http.MethodPut {
		cmd.Stdin = r.Body
		if err = cmd.Run(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	cmd.Stdout = w
	w.Header().Set("Content-Type", "application/gzip")
	if err = cmd.Run(); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func mountGuestCaches(root string, image bool, workspaceAt string) error {
	data := os.Getenv("LIKEDOCKER_HELPER_CACHES")
	if data == "" {
		return nil
	}
	if workspaceAt == "/cache" || strings.HasPrefix(workspaceAt, "/cache/") {
		return errors.New("workspace overlaps dependency cache")
	}
	var caches []rpc.GuestCache
	if err := json.Unmarshal([]byte(data), &caches); err != nil {
		return err
	}
	for _, c := range caches {
		if !c.Valid() {
			return errors.New("invalid guest cache mount")
		}
		attr := uint64(unix.MOUNT_ATTR_NOSUID | unix.MOUNT_ATTR_NODEV | unix.MOUNT_ATTR_NOEXEC)
		if c.ReadOnly {
			attr |= unix.MOUNT_ATTR_RDONLY
		}
		if err := bindGuestDir(root, "/cache/"+c.Tool, guestCacheBase, c.Lease+"/"+c.Tool, !image, attr); err != nil {
			return err
		}
	}
	return nil
}

// Resolve and pin every directory on both sides before publishing the mount.
func bindGuestDir(root, target, base, source string, create bool, attrs uint64) error {
	const flags = unix.O_PATH | unix.O_NOFOLLOW | unix.O_DIRECTORY | unix.O_CLOEXEC
	dest, err := unix.Open(root, flags, 0)
	if err != nil {
		return err
	}
	defer func() { unix.Close(dest) }()
	for _, part := range strings.Split(strings.TrimPrefix(target, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return errors.New("invalid guest mount path")
		}
		next, e := unix.Openat(dest, part, flags, 0)
		if errors.Is(e, unix.ENOENT) && create {
			if e = unix.Mkdirat(dest, part, 0755); e != nil && !errors.Is(e, unix.EEXIST) {
				return e
			}
			next, e = unix.Openat(dest, part, flags, 0)
		}
		if e != nil {
			return e
		}
		unix.Close(dest)
		dest = next
	}
	parent, err := unix.Open(base, flags, 0)
	if err != nil {
		return err
	}
	defer unix.Close(parent)
	src, err := unix.Openat2(parent, source, &unix.OpenHow{Flags: flags, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return err
	}
	defer unix.Close(src)
	tree, err := unix.OpenTree(src, "", unix.AT_EMPTY_PATH|unix.OPEN_TREE_CLONE|unix.OPEN_TREE_CLOEXEC)
	if err != nil {
		return err
	}
	defer unix.Close(tree)
	if attrs != 0 {
		if err = unix.MountSetattr(tree, "", unix.AT_EMPTY_PATH, &unix.MountAttr{Attr_set: attrs}); err != nil {
			return err
		}
	}
	return unix.MoveMount(tree, "", dest, "", unix.MOVE_MOUNT_F_EMPTY_PATH|unix.MOVE_MOUNT_T_EMPTY_PATH)
}
