package cmd

import "testing"

func TestValidateRunArgs(t *testing.T) {
	// no command and no image -> error
	if err := validateRunArgs(nil, ""); err == nil {
		t.Error("expected error for no command and no image")
	}
	// no command but image present -> ok (entrypoint will be used)
	if err := validateRunArgs(nil, "nginx:latest"); err != nil {
		t.Errorf("no-command+image should be ok, got %v", err)
	}
	// command present, no image -> ok (host rootfs)
	if err := validateRunArgs([]string{"echo", "hi"}, ""); err != nil {
		t.Errorf("command+no-image should be ok, got %v", err)
	}
}
