package rpc

import "testing"

func TestPackageManagementDoesNotAcceptToolCommands(t *testing.T) {
	if err := (Request{Op: OpInstall, Args: []string{"curl"}}).ValidateTool(); err == nil {
		t.Fatal("unprivileged tool accepted package management")
	}
	for _, arg := range []string{"-o", "./local.deb", "/usr/bin/sh", "a b", "https://example.org/pkg", ""} {
		if ValidatePackages([]string{arg}) == nil {
			t.Errorf("accepted %q", arg)
		}
	}
	if err := ValidatePackages([]string{"python3-dev", "libstdc++6"}); err != nil {
		t.Fatal(err)
	}
}
