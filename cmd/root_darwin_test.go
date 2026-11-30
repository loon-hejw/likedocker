package cmd

import (
	"errors"
	"testing"

	"github.com/hejw/likedocker/internal/runtime"
)

func TestMacCommandsRequireLinuxBeforeUsingHostState(t *testing.T) {
	t.Cleanup(func() { rootCmd.SetArgs(nil) })
	for _, args := range [][]string{{"run"}, {"volume", "ls"}, {"pipeline", "run", "missing.yaml"}} {
		rootCmd.SetArgs(args)
		if err := Execute(); !errors.Is(err, runtime.ErrRequiresLinux) {
			t.Errorf("%v returned %v, want the Linux host error", args, err)
		}
	}
}
