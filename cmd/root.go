package cmd

import (
	"github.com/spf13/cobra"
)

// rootCmd is the base "likedocker" command.
var rootCmd = &cobra.Command{
	Use:   "likedocker",
	Short: "likedocker - a mini container runtime built on Linux namespaces",
}

// Execute runs the root command. Called from main on the normal CLI path.
func Execute() error {
	return rootCmd.Execute()
}
