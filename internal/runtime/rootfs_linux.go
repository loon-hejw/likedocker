package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hejw/likedocker/internal/core/storage"
	"github.com/hejw/likedocker/internal/image"
)

// prepareRootfs mounts the image overlay under the caller-owned container directory.
// The caller unmounts the returned root before removing that directory.
func prepareRootfs(store *image.Store, imageRef, containerID string, uid, gid int) (string, image.ImageManifest, func() error, error) {
	ref, err := image.ParseReference(imageRef)
	if err != nil {
		return "", image.ImageManifest{}, nil, err
	}
	m, err := store.Lookup(ref)
	if err != nil {
		return "", image.ImageManifest{}, nil, fmt.Errorf("image %q not found: %w", imageRef, err)
	}
	if len(m.Layers) == 0 {
		return "", image.ImageManifest{}, nil, fmt.Errorf("image %q has no layers", imageRef)
	}

	lock, err := store.LockLayers(true)
	if err != nil {
		return "", m, nil, err
	}
	defer lock.Close()
	view, err := store.View(context.Background(), m)
	if err != nil {
		return "", m, nil, err
	}
	var lower string
	if uid > 0 {
		lower, err = store.MaterializeServiceRoot(context.Background(), view, uid, gid)
	} else {
		lower, err = store.MaterializeRoot(context.Background(), view)
	}
	if err != nil {
		return "", m, nil, err
	}
	cdir := storage.ContainerDir(store.Root, containerID)
	upper := filepath.Join(cdir, "upper")
	work := filepath.Join(cdir, "work")
	merged := filepath.Join(cdir, "merged")

	for _, d := range []string{upper, work, merged} {
		if err := os.MkdirAll(d, 0755); err != nil {
			return "", image.ImageManifest{}, nil, fmt.Errorf("create %s: %w", d, err)
		}
	}
	if uid > 0 {
		if err := os.Chown(upper, uid, gid); err != nil {
			return "", m, nil, err
		}
	}

	owner := filepath.Join(cdir, "image-root.json")
	if err := storage.WriteJSON(owner, map[string]string{"image_root": lower}, 0755, 0600); err != nil {
		return "", m, nil, err
	}
	if err := store.BindRoot(owner); err != nil {
		return "", m, nil, err
	}
	if err := image.MountOverlay([]string{lower}, upper, work, merged); err != nil {
		return "", image.ImageManifest{}, nil, err
	}

	cleanup := func() error { return image.UnmountOverlay(merged) }
	return merged, m, cleanup, nil
}
