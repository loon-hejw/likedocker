package cmd

import (
	"github.com/hejw/likedocker/internal/runtime"
	"github.com/spf13/cobra"
)

var (
	runHostname string
	runImage    string
	runMemory   string
	runCPU      string
)

var runCmd = &cobra.Command{
	Use:   "run [flags] -- COMMAND [ARG...]",
	Short: "Run a command in a new set of namespaces",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		spec := runtime.ContainerSpec{
			Hostname: runHostname,
			Image:    runImage,
			Memory:   runMemory,
			CPU:      runCPU,
			Args:     args,
		}
		return runtime.Run(spec)
	},
}

func init() {
	runCmd.Flags().StringVar(&runHostname, "hostname", "likedocker", "hostname inside the container")
	runCmd.Flags().StringVar(&runImage, "image", "", "image to use as the container rootfs (name:tag); empty uses the host rootfs")
	runCmd.Flags().StringVar(&runMemory, "memory", "", "memory limit, e.g. 256m or 1g; empty means no limit")
	runCmd.Flags().StringVar(&runCPU, "cpu", "", "cpu limit, e.g. 0.5 or 50%; empty means no limit")
	rootCmd.AddCommand(runCmd)
}
