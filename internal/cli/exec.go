package cli

import (
	"errors"
	"os/exec"
	"syscall"

	"github.com/hejw/likedocker/internal/runtime"
	"github.com/hejw/likedocker/internal/state"
	"github.com/spf13/cobra"
)

func foregroundExit(err error) error {
	var ex *exec.ExitError
	if errors.As(err, &ex) {
		if status, ok := ex.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return exitStatus(128 + status.Signal())
		}
		return exitStatus(ex.ExitCode())
	}
	return err
}

func addExecCommands(rootCmd *cobra.Command, root string) {
	execCmd := &cobra.Command{
		Annotations: map[string]string{linuxOnly: "true"},
		Use:         "exec <id> -- COMMAND [ARG...]",
		Short:       "Run a command inside a running container",
		Args:        cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			st := state.NewStore(root)
			id := args[0]
			return foregroundExit(runtime.ExecWithIO(st, id, args[1:], cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()))
		},
	}

	rootCmd.AddCommand(execCmd)
}
