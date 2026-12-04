//go:build !linux

package cli

import "github.com/spf13/cobra"

func addOCI(*cobra.Command) {}

func configureClassic(*cobra.Command, string) {}
