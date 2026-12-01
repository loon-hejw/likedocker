package rpc

import (
	"errors"
	"regexp"
)

const OpInstall = "install-packages"

var packageName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,127}$`)

func ValidatePackages(names []string) error {
	if len(names) == 0 || len(names) > 64 {
		return errors.New("install requires 1 to 64 package names")
	}
	for _, n := range names {
		if !packageName.MatchString(n) {
			return errors.New("invalid repository package name")
		}
	}
	return nil
}
