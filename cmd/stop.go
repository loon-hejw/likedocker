package cmd

import (
	"fmt"

	"github.com/hejw/likedocker/internal/runtime"
	"github.com/hejw/likedocker/internal/state"
	"github.com/spf13/cobra"
)

var stopCmd = &cobra.Command{
	Use:   "stop <id>",
	Short: "Stop a running container (SIGTERM, then SIGKILL)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		st := state.DefaultStore()
		if err := runtime.StopContainer(st, args[0]); err != nil {
			return err
		}
		fmt.Println(args[0])
		return nil
	},
}

func init() {
	rootCmd.AddCommand(stopCmd)
}
