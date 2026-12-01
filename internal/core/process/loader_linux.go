package process

import (
	"context"
	"os/exec"
	"path/filepath"
)

func BundledCommand(ctx context.Context, dir, name string, args ...string) *exec.Cmd {
	if dir == "" {
		return exec.CommandContext(ctx, name, args...)
	}
	flags := []string{"--inhibit-cache", "--library-path", filepath.Join(dir, "lib"), filepath.Join(dir, name)}
	return exec.CommandContext(ctx, filepath.Join(dir, "ld.so"), append(flags, args...)...)
}
