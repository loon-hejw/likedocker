//go:build !linux

package diskquota

import "errors"

func Assign(string, int) error                   { return errors.New("XFS project quota requires Linux") }
func Supported(string) bool                      { return false }
func Remove(_ string, remove func() error) error { return remove() }
