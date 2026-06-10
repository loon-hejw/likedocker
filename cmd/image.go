package cmd

import (
	"fmt"

	"github.com/hejw/likedocker/internal/image"
	"github.com/spf13/cobra"
)

var imageCmd = &cobra.Command{
	Use:   "image",
	Short: "Manage images",
}

var imageImportCmd = &cobra.Command{
	Use:   "import <tar> <name:tag>",
	Short: "Import a rootfs tar (optionally gzipped) as an image",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		tarPath := args[0]
		name, tag := image.ParseImageRef(args[1])
		store := image.DefaultStore()
		if err := store.Import(tarPath, name, tag); err != nil {
			return err
		}
		fmt.Printf("Imported %s:%s\n", name, tag)
		return nil
	},
}

func init() {
	imageCmd.AddCommand(imageImportCmd)
	rootCmd.AddCommand(imageCmd)
}
