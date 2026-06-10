package runtime

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/hejw/likedocker/internal/image"
)

// prepareRootfs sets up an overlay mount for the container: it resolves the
// image's read-only layer as the lower dir, creates the container's upper/work/
// merged dirs, and mounts an overlay at merged. It returns the merged mountpoint
// (the container's future root) and a cleanup function that unmounts the overlay
// and removes the container dir.
func prepareRootfs(store *image.Store, imageRef, containerID string) (string, func(), error) {
	name, tag := image.ParseImageRef(imageRef)
	lower := store.LayerDir(name, tag)

	if _, err := os.Stat(lower); err != nil {
		return "", nil, fmt.Errorf("image %q not found (looked in %s): %w", imageRef, lower, err)
	}

	cdir := store.ContainerDir(containerID)
	upper := filepath.Join(cdir, "upper")
	work := filepath.Join(cdir, "work")
	merged := filepath.Join(cdir, "merged")

	for _, d := range []string{upper, work, merged} {
		if err := os.MkdirAll(d, 0755); err != nil {
			return "", nil, fmt.Errorf("create %s: %w", d, err)
		}
	}

	if err := image.MountOverlay(lower, upper, work, merged); err != nil {
		return "", nil, err
	}

	cleanup := func() {
		_ = image.UnmountOverlay(merged)
		_ = os.RemoveAll(cdir)
	}
	return merged, cleanup, nil
}
