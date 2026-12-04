//go:build !linux

package image

import "context"

func (s *Store) prepareNativeLayer(string, string, map[string]Member) error { return nil }

func (s *Store) sandboxLowers(context.Context, *View, bool) ([]string, error) { return nil, nil }
