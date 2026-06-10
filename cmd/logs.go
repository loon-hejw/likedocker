package cmd

import (
	"os"

	"github.com/hejw/likedocker/internal/runtime"
	"github.com/hejw/likedocker/internal/state"
	"github.com/spf13/cobra"
)

var logsCmd = &cobra.Command{
	Use:   "logs <id>",
	Short: "Show a container's output (background containers only)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Validate the container exists before reading logs.
		st := state.DefaultStore()
		if _, err := st.Load(args[0]); err != nil {
			return err
		}
		data, err := runtime.ReadLogs(st.Root, args[0])
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(data)
		return err
	},
}

func init() {
	rootCmd.AddCommand(logsCmd)
}
