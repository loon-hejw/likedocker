package cmd

import (
	"github.com/hejw/likedocker/internal/runtime"
	"github.com/spf13/cobra"
)

func init() {
	// Help and shell completion use the same command tree on both platforms.
	// Operational commands use state and credentials belonging to the Linux host.
	rootCmd.PersistentPreRunE = func(command *cobra.Command, _ []string) error {
		for c := command; c != nil; c = c.Parent() {
			switch c.Name() {
			case "help", "completion", cobra.ShellCompRequestCmd:
				return nil
			}
		}
		return runtime.ErrRequiresLinux
	}
}
