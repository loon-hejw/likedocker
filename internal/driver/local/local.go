// Package local selects a backend supported by this host.
package local

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/hejw/likedocker/internal/core/storage"
	"github.com/hejw/likedocker/internal/driver"
	"github.com/hejw/likedocker/internal/sandbox/session"
)

type Options struct{ StateRoot, Bundle, VMConfig, Executable, SessionDir string }

func (o Options) Root() (string, error) {
	if o.StateRoot != "" {
		if !filepath.IsAbs(o.StateRoot) {
			return "", errors.New("state root must be absolute")
		}
		return o.StateRoot, nil
	}
	if configured := os.Getenv("LIKEDOCKER_ROOT"); configured != "" {
		if !filepath.IsAbs(configured) {
			return "", errors.New("LIKEDOCKER_ROOT must be absolute")
		}
		return configured, nil
	}
	if useSystemStore() {
		return storage.DefaultRoot, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		if bundle, e := o.bundlePath(); e == nil && bundle != "" {
			return filepath.Join(bundle, "data"), nil
		}
		return "", err
	}
	return filepath.Join(base, "likedocker"), nil
}

func (o Options) bundlePath() (string, error) {
	bundle := o.Bundle
	if bundle == "" {
		bundle = os.Getenv("LIKEDOCKER_BUNDLE")
	}
	if bundle != "" {
		return bundle, nil
	}
	exe := o.Executable
	if exe == "" {
		var err error
		exe, err = os.Executable()
		if err != nil {
			return "", err
		}
	}
	exe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	bundle = filepath.Dir(exe)
	if _, err = os.Stat(filepath.Join(bundle, "runtime", "sources.lock")); err == nil {
		return bundle, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return "", nil
}

func (o Options) Sessions(root string) (*session.Manager, error) {
	bundle, err := o.bundlePath()
	if err != nil {
		return nil, err
	}
	if bundle != "" {
		return o.openBundle(bundle)
	}
	if o.SessionDir != "" {
		return session.OpenAt("", o.SessionDir)
	}
	return session.OpenAt("", filepath.Join(root, "sessions"))
}

func (o Options) openBundle(bundle string) (*session.Manager, error) {
	if o.SessionDir != "" {
		return session.OpenAt(bundle, o.SessionDir)
	}
	if o.StateRoot != "" {
		return session.OpenAt(bundle, filepath.Join(o.StateRoot, "sessions"))
	}
	return session.Open(bundle)
}

func Open(name string, o Options) (driver.Backend, error) {
	root, err := o.Root()
	if err != nil {
		return nil, err
	}
	return open(name, o, root)
}
