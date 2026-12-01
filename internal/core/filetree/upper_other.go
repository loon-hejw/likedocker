//go:build !linux

package filetree

import (
	"archive/tar"
	"errors"
	"os"
)

func setUpperHeader(string, *tar.Header) error {
	return errors.New("writable OCI layers require Linux")
}
func restoreUpperHeader(string, *tar.Header) error {
	return errors.New("writable OCI layers require Linux")
}
func makeWhiteout(string) error { return errors.New("overlay whiteouts require Linux") }

func upperInode(os.FileInfo) string { return "" }
