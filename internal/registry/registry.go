// Package registry pulls images from OCI registries using go-containerregistry
// and stores them as content-addressed layers in the image store.
package registry

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/hejw/likedocker/internal/auth"
	"github.com/hejw/likedocker/internal/image"
)

// PulledImage summarizes a completed pull.
type PulledImage struct {
	Name     string
	Tag      string
	Registry string
	Platform string
	Layers   []string // diffIDs, bottom->top
}

// staticAuth adapts likedocker credentials to ggcr's authn.Authenticator.
type staticAuth struct{ c auth.Credentials }

func (s staticAuth) Authorization() (*authn.AuthConfig, error) {
	if s.c.IsEmpty() {
		return &authn.AuthConfig{}, nil
	}
	return &authn.AuthConfig{Username: s.c.Username, Password: s.c.Password}, nil
}

// Pull fetches ref for the given platform ("os/arch", empty = host linux),
// extracts its layers into store, writes a manifest, and returns a summary.
func Pull(store *image.Store, ref, platform string, creds auth.Credentials) (*PulledImage, error) {
	r, err := name.ParseReference(ref, name.Insecure)
	if err != nil {
		return nil, fmt.Errorf("parse ref %q: %w", ref, err)
	}

	plat, err := parsePlatform(platform)
	if err != nil {
		return nil, err
	}

	authOpt := remote.WithAuth(staticAuth{creds})
	if creds.IsEmpty() {
		authOpt = remote.WithAuthFromKeychain(authn.DefaultKeychain)
	}

	img, err := remote.Image(r, authOpt, remote.WithPlatform(plat))
	if err != nil {
		return nil, fmt.Errorf("fetch image: %w", err)
	}

	cfg, err := img.ConfigFile()
	if err != nil {
		return nil, fmt.Errorf("read image config: %w", err)
	}

	layers, err := img.Layers()
	if err != nil {
		return nil, fmt.Errorf("read layers: %w", err)
	}

	diffIDs := make([]string, 0, len(layers))
	for _, l := range layers {
		diffID, err := storeLayer(store, l)
		if err != nil {
			return nil, err
		}
		diffIDs = append(diffIDs, diffID)
	}

	// Store under the name the user typed (matching how run/rmi look it up via
	// image.ParseImageRef), not ggcr's normalized RepositoryStr ("library/...").
	storeName, storeTag := image.ParseImageRef(ref)
	m := image.ImageManifest{
		Name:       storeName,
		Tag:        storeTag,
		Registry:   r.Context().RegistryStr(),
		Platform:   plat.OS + "/" + plat.Architecture,
		Env:        cfg.Config.Env,
		Entrypoint: cfg.Config.Entrypoint,
		Cmd:        cfg.Config.Cmd,
		WorkingDir: cfg.Config.WorkingDir,
		Layers:     diffIDs,
		PulledAt:   time.Now().UTC(),
	}
	if err := store.WriteImageManifest(m); err != nil {
		return nil, fmt.Errorf("write manifest: %w", err)
	}

	return &PulledImage{
		Name: m.Name, Tag: m.Tag, Registry: m.Registry,
		Platform: m.Platform, Layers: diffIDs,
	}, nil
}

// storeLayer extracts one layer into the content-addressed store and returns
// its diffID. The reader is closed before returning so layers are processed
// one at a time rather than all held open at once.
func storeLayer(store *image.Store, l v1.Layer) (string, error) {
	dh, err := l.DiffID()
	if err != nil {
		return "", fmt.Errorf("layer diffID: %w", err)
	}
	diffID := dh.String() // "sha256:<hex>"
	rc, err := l.Uncompressed()
	if err != nil {
		return "", fmt.Errorf("open layer %s: %w", diffID, err)
	}
	defer rc.Close()
	if err := store.StoreLayerKnown(diffID, rc); err != nil {
		return "", fmt.Errorf("store layer %s: %w", diffID, err)
	}
	return diffID, nil
}

func parsePlatform(s string) (v1.Platform, error) {
	if s == "" {
		return v1.Platform{OS: "linux", Architecture: runtime.GOARCH}, nil
	}
	parts := strings.SplitN(s, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return v1.Platform{}, fmt.Errorf("invalid platform %q (want os/arch)", s)
	}
	return v1.Platform{OS: parts[0], Architecture: parts[1]}, nil
}
