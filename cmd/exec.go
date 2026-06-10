package cmd

import (
	"github.com/hejw/likedocker/internal/runtime"
	"github.com/hejw/likedocker/internal/state"
	"github.com/spf13/cobra"
)

var execCmd = &cobra.Command{
	Use:   "exec <id> -- COMMAND [ARG...]",
	Short: "Run a command inside a running container",
	Args:  cobra.MinimumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		st := state.DefaultStore()
		id := args[0]
		return runtime.ExecInContainer(st, id, args[1:])
	},
}

func init() {
	rootCmd.AddCommand(execCmd)
}
