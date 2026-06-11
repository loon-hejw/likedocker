package image

import (
	"fmt"
	"strings"
	"syscall"
)

// buildOverlayOptions builds the mount option string. lowers is ordered
// top (highest priority) first, base last — matching overlayfs lowerdir order.
func buildOverlayOptions(lowers []string, upper, work string) string {
	return fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s",
		strings.Join(lowers, ":"), upper, work)
}

// MountOverlay mounts an overlay at merged, layering upper (writable) over the
// ordered lowers (top first, base last), using work as scratch space.
func MountOverlay(lowers []string, upper, work, merged string) error {
	opts := buildOverlayOptions(lowers, upper, work)
	if err := syscall.Mount("overlay", merged, "overlay", 0, opts); err != nil {
		return fmt.Errorf("mount overlay at %s: %w", merged, err)
	}
	return nil
}

// UnmountOverlay unmounts the overlay filesystem at merged.
func UnmountOverlay(merged string) error {
	if err := syscall.Unmount(merged, 0); err != nil {
		return fmt.Errorf("unmount overlay at %s: %w", merged, err)
	}
	return nil
}
