package isolation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/hejw/likedocker/internal/core/filetree"
	"github.com/hejw/likedocker/internal/core/safefs"
	"golang.org/x/sys/unix"
)

// WithJobWorkspace publishes a fresh generation after a rootful job has exited.
// The callback reports whether the command completed. Only completed commands publish.
func WithJobWorkspace(ctx context.Context, dir, taskDir string, run func(string) (completed bool, err error)) (err error) {
	if dir == "" || os.Geteuid() != 0 {
		_, err := run(dir)
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	parent, err := safefs.OpenPhysicalDirectory(filepath.Dir(dir))
	if err != nil {
		return err
	}
	defer parent.Close()
	info, err := parent.Stat()
	if err != nil {
		return err
	}
	if info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("rootful job workspace requires a private root-owned parent directory")
	}
	base := filepath.Base(dir)
	fd, err := unix.Openat(int(parent.Fd()), base, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open job workspace: %w", err)
	}
	source := os.NewFile(uintptr(fd), dir)
	defer source.Close()
	original, err := source.Stat()
	if err != nil {
		return err
	}
	if original.Sys().(*syscall.Stat_t).Uid != 0 {
		return errors.New("rootful job workspace must be owned by root")
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("lock job workspace: %w", err)
	}

	taskDir, err = filepath.Abs(taskDir)
	if err != nil {
		return err
	}
	if taskDir == dir || strings.HasPrefix(taskDir, dir+"/") {
		return errors.New("job workspace contains the task directory")
	}
	if err := checkWorkspaceMounts(dir); err != nil {
		return err
	}
	parentPath := fmt.Sprintf("/proc/self/fd/%d", parent.Fd())
	stage, err := os.MkdirTemp(parentPath, ".job-publish-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, filetree.RemoveTree(stage)) }()
	// Probe the publication filesystem before the command can have side effects.
	a, b := filepath.Join(stage, "probe-a"), filepath.Join(stage, "probe-b")
	if err := os.Mkdir(a, 0700); err != nil {
		return err
	}
	if err := os.Mkdir(b, 0700); err != nil {
		return err
	}
	if err := filetree.ExchangeDirs(a, b); err != nil {
		return fmt.Errorf("job workspace requires directory exchange: %w", err)
	}

	// Bind only a manager-owned path. Renaming an ancestor of the caller's
	// directory can never redirect the job's writable mount.
	scratch, err := os.MkdirTemp(taskDir, ".job-work-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, filetree.RemoveTree(scratch)) }()
	work, publish := filepath.Join(scratch, "workspace"), filepath.Join(stage, "publish")
	if err = filetree.CloneTree(ctx, fmt.Sprintf("/proc/self/fd/%d/.", fd), work); err != nil {
		return err
	}
	complete, err := run(work)
	if err != nil || !complete {
		return err
	}
	if err = filetree.CloneTree(ctx, work, publish); err != nil {
		return err
	}
	dest := filepath.Join(parentPath, base)
	current, err := os.Lstat(dest)
	if err != nil {
		return err
	}
	if !os.SameFile(original, current) {
		return errors.New("job workspace changed during execution")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// The old generation will be removed after the exchange. Never retire a
	// tree containing a live mount, including a nested bind on the same device.
	canonical, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", fd))
	if err != nil {
		return err
	}
	if err := checkWorkspaceMounts(canonical); err != nil {
		return err
	}
	return filetree.ExchangeDirs(publish, dest)
}

func checkWorkspaceMounts(dir string) error {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\")
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		mount := unescape.Replace(fields[4])
		if mount == dir || strings.HasPrefix(mount, dir+"/") {
			return fmt.Errorf("cannot exchange job workspace containing mount %s", mount)
		}
	}
	return nil
}
