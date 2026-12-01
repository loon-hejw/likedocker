package main

import (
	"encoding/json"
	"errors"
	"fmt"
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
		target := root
		for _, part := range []string{"cache", c.Tool} {
			target = filepath.Join(target, part)
			st, err := os.Lstat(target)
			if errors.Is(err, os.ErrNotExist) && !image {
				err = physicalDirectory(target)
			} else if err == nil && !st.IsDir() {
				return fmt.Errorf("cache target %s must be a directory", target)
			}
			if err != nil {
				return err
			}
		}
		source := filepath.Join(guestCacheBase, c.Lease, c.Tool)
		if err := unix.Mount(source, target, "", unix.MS_BIND, ""); err != nil {
			return err
		}
		flags := uintptr(unix.MS_REMOUNT | unix.MS_BIND | unix.MS_NOSUID | unix.MS_NODEV)
		if c.ReadOnly {
			flags |= unix.MS_RDONLY
		}
		if err := unix.Mount("", target, "", flags, ""); err != nil {
			return err
		}
	}
	return nil
}
