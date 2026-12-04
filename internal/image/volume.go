package image

import (
	"context"
	"errors"
)

// PreparedVolume represents a content-addressed, read-only OCI Image Volume
// that can be shared across multiple concurrent container or MicroVM sandboxes
// without duplicating layer data.
type PreparedVolume struct {
	Key    string
	View   *View
	Lowers []string
}

// PrepareImageVolume builds a verified read-only View and immutable lower-layer
// directory list for an OCI Image Volume manifest.
func PrepareImageVolume(ctx context.Context, store *Store, m ImageManifest) (*PreparedVolume, error) {
	if store == nil {
		return nil, errors.New("image store is required")
	}
	if len(m.Layers) == 0 {
		return nil, errors.New("image volume manifest has no layers")
	}
	v, err := store.View(ctx, m)
	if err != nil {
		return nil, err
	}
	lowers := make([]string, 0, len(m.Layers))
	for _, id := range m.Layers {
		lowers = append(lowers, store.LayerPath(id))
	}
	return &PreparedVolume{
		Key:    v.Key,
		View:   v,
		Lowers: lowers,
	}, nil
}
