package cmd

import (
	"github.com/hejw/likedocker/internal/runtime"
	"github.com/spf13/cobra"
)

var (
	runHostname string
	runImage    string
)

var runCmd = &cobra.Command{
	Use:   "run [flags] -- COMMAND [ARG...]",
	Short: "Run a command in a new set of namespaces",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		spec := runtime.ContainerSpec{
			Hostname: runHostname,
			Image:    runImage,
			Args:     args,
		}
		return runtime.Run(spec)
	},
}

func init() {
	runCmd.Flags().StringVar(&runHostname, "hostname", "likedocker", "hostname inside the container")
	runCmd.Flags().StringVar(&runImage, "image", "", "image to use as the container rootfs (name:tag); empty uses the host rootfs")
	rootCmd.AddCommand(runCmd)
}
