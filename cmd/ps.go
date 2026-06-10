package cmd

import (
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/hejw/likedocker/internal/state"
	"github.com/spf13/cobra"
)

var psAll bool

var psCmd = &cobra.Command{
	Use:   "ps",
	Short: "List containers",
	RunE: func(cmd *cobra.Command, args []string) error {
		st := state.DefaultStore()
		list, err := st.List()
		if err != nil {
			return err
		}

		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "CONTAINER ID\tNAME\tIMAGE\tSTATUS\tPID")
		for _, c := range list {
			// Reconcile: a container marked running whose process died is
			// re-marked exited (and persisted).
			if err := st.Reconcile(c); err != nil {
				return err
			}
			if !psAll && c.Status != state.StatusRunning {
				continue
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\n", c.ID, c.Name, c.Image, c.Status, c.PID)
		}
		return w.Flush()
	},
}

func init() {
	psCmd.Flags().BoolVarP(&psAll, "all", "a", false, "show all containers (default shows just running)")
	rootCmd.AddCommand(psCmd)
}
