package cmd

import (
	"github.com/spf13/cobra"
)

// rootCmd is the base "likedocker" command.
//
// SilenceUsage/SilenceErrors keep failures terse: a command returning an error
// should not dump its usage text, and the single "error: ..." line is printed
// by main, so cobra's own "Error: ..." print is suppressed to avoid duplication.
var rootCmd = &cobra.Command{
	Use:           "likedocker",
	Short:         "likedocker - a mini container runtime built on Linux namespaces",
	SilenceUsage:  true,
	SilenceErrors: true,
}

// Execute runs the root command. Called from main on the normal CLI path.
func Execute() error {
	return rootCmd.Execute()
}
