package cmd

import (
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/hejw/likedocker/internal/image"
	"github.com/spf13/cobra"
)

var imagesCmd = &cobra.Command{
	Use:   "images",
	Short: "List local images",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		store := image.DefaultStore()
		imgs, err := store.ListImages()
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "REPOSITORY\tTAG\tREGISTRY\tPLATFORM\tLAYERS")
		for _, m := range imgs {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\n", m.Name, m.Tag, m.Registry, m.Platform, len(m.Layers))
		}
		return w.Flush()
	},
}

var rmiCmd = &cobra.Command{
	Use:   "rmi <name:tag>",
	Short: "Remove a local image",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name, tag := image.ParseImageRef(args[0])
		store := image.DefaultStore()
		if err := store.RemoveImage(name, tag); err != nil {
			return err
		}
		fmt.Printf("Removed %s:%s\n", name, tag)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(imagesCmd)
	rootCmd.AddCommand(rmiCmd)
}
