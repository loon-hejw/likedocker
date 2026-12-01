package cachemount

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/hejw/likedocker/internal/diskquota"
	"golang.org/x/sys/unix"
)

func CheckScratch() error {
	if os.Geteuid() == 0 {
		return nil
	}
	if err := unix.Access("/dev/fuse", unix.R_OK|unix.W_OK); err != nil {
		return fmt.Errorf("rootless dependency cache requires /dev/fuse: %w", err)
	}
	for _, tool := range []string{"mke2fs", "fuse2fs", "fusermount3"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("rootless dependency cache: %w", err)
		}
	}
	return nil
}

func mountScratch(ctx context.Context, dir, target string, bytes int64) (func() error, error) {
	if bytes%(1<<30) == 0 && diskquota.Supported(target) {
		if err := diskquota.Assign(target, int(bytes>>30)); err != nil {
			return nil, err
		}
		return func() error { return diskquota.Remove(target, func() error { return os.RemoveAll(target) }) }, nil
	}
	image := filepath.Join(dir, "scratch.ext4")
	f, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	if err = errors.Join(f.Truncate(bytes), f.Close()); err != nil {
		return nil, err
	}
	rootOwner := fmt.Sprintf("root_owner=%d:%d", os.Geteuid(), os.Getegid())
	if out, err := exec.CommandContext(ctx, "mke2fs", "-E", rootOwner, "-q", "-t", "ext4", "-m", "0", "-N", "100000", "-F", image).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("create bounded cache disk: %w: %s", err, out)
	}
	if os.Geteuid() != 0 {
		if out, err := exec.CommandContext(ctx, "fuse2fs", image, target, "-o", "nosuid,nodev").CombinedOutput(); err != nil {
			return nil, fmt.Errorf("mount rootless cache disk: %w: %s", err, out)
		}
	} else if out, err := exec.CommandContext(ctx, "mount", "-t", "ext4", "-o", "loop,nosuid,nodev", image, target).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("mount bounded cache disk: %w: %s", err, out)
	}
	return func() error { return recoverScratch(dir) }, nil
}

func recoverScratch(dir string) error {
	target := filepath.Join(dir, "tree")
	if _, err := os.Stat(filepath.Join(dir, "scratch.ext4")); errors.Is(err, os.ErrNotExist) {
		if diskquota.Supported(target) {
			return diskquota.Remove(target, func() error { return os.RemoveAll(target) })
		}
		return nil
	} else if err != nil {
		return err
	}
	var parent, tree unix.Stat_t
	if err := unix.Stat(dir, &parent); err != nil {
		return err
	}
	if err := unix.Stat(target, &tree); !errors.Is(err, unix.ENOTCONN) {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if tree.Dev == parent.Dev {
			return nil
		}
	}
	if os.Geteuid() != 0 {
		if out, err := exec.Command("fusermount3", "-u", target).CombinedOutput(); err != nil {
			return fmt.Errorf("unmount cache: %w: %s", err, out)
		}
		return nil
	}
	return unix.Unmount(target, 0)
}
