//go:build linux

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
//
// On error the returned cleanup func is nil and prepareRootfs has already
// removed anything it created, so the caller must check the error before
// deferring cleanup (deferring a nil func panics).
func prepareRootfs(store *image.Store, imageRef, containerID string) (string, image.ImageManifest, func(), error) {
	name, tag := image.ParseImageRef(imageRef)
	m, err := store.ReadImageManifest(name, tag)
	if err != nil {
		return "", image.ImageManifest{}, nil, fmt.Errorf("image %q not found: %w", imageRef, err)
	}
	if len(m.Layers) == 0 {
		return "", image.ImageManifest{}, nil, fmt.Errorf("image %q has no layers", imageRef)
	}

	// manifest layers are bottom->top; overlay lowerdir wants top->bottom.
	lowers := make([]string, 0, len(m.Layers))
	for i := len(m.Layers) - 1; i >= 0; i-- {
		p := store.LayerPath(m.Layers[i])
		if _, err := os.Stat(p); err != nil {
			return "", image.ImageManifest{}, nil, fmt.Errorf("missing layer %s for %q: %w", m.Layers[i], imageRef, err)
		}
		lowers = append(lowers, p)
	}

	cdir := store.ContainerDir(containerID)
	upper := filepath.Join(cdir, "upper")
	work := filepath.Join(cdir, "work")
	merged := filepath.Join(cdir, "merged")

	for _, d := range []string{upper, work, merged} {
		if err := os.MkdirAll(d, 0755); err != nil {
			_ = os.RemoveAll(cdir)
			return "", image.ImageManifest{}, nil, fmt.Errorf("create %s: %w", d, err)
		}
	}

	if err := image.MountOverlay(lowers, upper, work, merged); err != nil {
		_ = os.RemoveAll(cdir)
		return "", image.ImageManifest{}, nil, err
	}

	cleanup := func() {
		_ = image.UnmountOverlay(merged)
		_ = os.RemoveAll(cdir)
	}
	return merged, m, cleanup, nil
}
