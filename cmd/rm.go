package cmd

import (
	"fmt"

	"github.com/hejw/likedocker/internal/runtime"
	"github.com/hejw/likedocker/internal/state"
	"github.com/spf13/cobra"
)

var rmForce bool

var rmCmd = &cobra.Command{
	Use:   "rm <id>",
	Short: "Remove a container (unmounts rootfs, deletes cgroup and metadata)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		st := state.DefaultStore()
		if err := runtime.RemoveContainer(st, args[0], rmForce); err != nil {
			return err
		}
		fmt.Println(args[0])
		return nil
	},
}

func init() {
	rmCmd.Flags().BoolVarP(&rmForce, "force", "f", false, "force removal of a running container (SIGKILL)")
	rootCmd.AddCommand(rmCmd)
}
