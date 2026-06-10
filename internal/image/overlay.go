package image

import (
	"fmt"
	"syscall"
)

// buildOverlayOptions builds the mount option string for an overlay mount.
func buildOverlayOptions(lower, upper, work string) string {
	return fmt.Sprintf("lowerdir=%s,upperdir=%s,workdir=%s", lower, upper, work)
}

// MountOverlay mounts an overlay filesystem at merged, layering upper (writable)
// over lower (read-only image layer), using work as overlayfs scratch space.
func MountOverlay(lower, upper, work, merged string) error {
	opts := buildOverlayOptions(lower, upper, work)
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
