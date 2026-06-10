package cmd

import (
	"errors"

	"github.com/hejw/likedocker/internal/runtime"
	"github.com/spf13/cobra"
)

var runHostname string

var runCmd = &cobra.Command{
	Use:   "run [flags] -- COMMAND [ARG...]",
	Short: "Run a command in a new set of namespaces",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return errors.New("a command to run is required")
		}
		spec := runtime.ContainerSpec{
			Hostname: runHostname,
			Args:     args,
		}
		return runtime.Run(spec)
	},
}

func init() {
	runCmd.Flags().StringVar(&runHostname, "hostname", "likedocker", "hostname inside the container")
	rootCmd.AddCommand(runCmd)
}
