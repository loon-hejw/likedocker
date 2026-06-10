package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/hejw/likedocker/internal/state"
	"github.com/spf13/cobra"
)

var inspectCmd = &cobra.Command{
	Use:   "inspect <id>",
	Short: "Show a container's metadata as JSON",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		st := state.DefaultStore()
		c, err := st.Load(args[0])
		if err != nil {
			return err
		}
		if err := st.Reconcile(c); err != nil {
			return err
		}
		data, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
		return nil
	},
}

func init() {
	rootCmd.AddCommand(inspectCmd)
}
