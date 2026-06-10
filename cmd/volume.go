package cmd

import (
	"fmt"

	"github.com/hejw/likedocker/internal/volume"
	"github.com/spf13/cobra"
)

var volumeCmd = &cobra.Command{
	Use:   "volume",
	Short: "Manage volumes",
}

var volumeCreateCmd = &cobra.Command{
	Use:   "create <name>",
	Short: "Create a named volume",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := volume.DefaultStore().Create(args[0]); err != nil {
			return err
		}
		fmt.Println(args[0])
		return nil
	},
}

var volumeLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "List volumes",
	RunE: func(cmd *cobra.Command, args []string) error {
		names, err := volume.DefaultStore().List()
		if err != nil {
			return err
		}
		for _, n := range names {
			fmt.Println(n)
		}
		return nil
	},
}

var volumeRmCmd = &cobra.Command{
	Use:   "rm <name>",
	Short: "Remove a named volume and its data",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := volume.DefaultStore().Remove(args[0]); err != nil {
			return err
		}
		fmt.Println(args[0])
		return nil
	},
}

func init() {
	volumeCmd.AddCommand(volumeCreateCmd)
	volumeCmd.AddCommand(volumeLsCmd)
	volumeCmd.AddCommand(volumeRmCmd)
	rootCmd.AddCommand(volumeCmd)
}
