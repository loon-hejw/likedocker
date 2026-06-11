package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/hejw/likedocker/internal/pipeline"
	"github.com/hejw/likedocker/internal/state"
	"github.com/spf13/cobra"
)

var (
	pipelineContext       string
	pipelineKeepWorkspace bool
)

var pipelineCmd = &cobra.Command{
	Use:   "pipeline",
	Short: "Run CI pipelines",
}

var pipelineRunCmd = &cobra.Command{
	Use:   "run <file.yaml>",
	Short: "Run a pipeline defined in a YAML file",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		yamlPath := args[0]
		data, err := os.ReadFile(yamlPath)
		if err != nil {
			return err
		}
		p, err := pipeline.Parse(data)
		if err != nil {
			return err
		}
		absYaml, err := filepath.Abs(yamlPath)
		if err != nil {
			return err
		}
		p.Context = pipeline.ResolveContext(filepath.Dir(absYaml), pipelineContext, p.Context)
		return pipeline.Execute(p, pipelineKeepWorkspace)
	},
}

var pipelineLsCmd = &cobra.Command{
	Use:   "ls",
	Short: "List pipeline runs",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		st := state.DefaultStore()
		runs, err := pipeline.ListRuns(st.Root)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "RUN ID\tSTATUS\tSTAGES\tCREATED")
		for _, r := range runs {
			fmt.Fprintf(w, "%s\t%s\t%d\t%s\n", r.RunID, r.Status, len(r.Stages), r.CreatedAt.Format(time.RFC3339))
		}
		return w.Flush()
	},
}

var pipelineInspectCmd = &cobra.Command{
	Use:   "inspect <run-id>",
	Short: "Show a pipeline run record as JSON",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		st := state.DefaultStore()
		rec, err := pipeline.LoadRun(st.Root, args[0])
		if err != nil {
			return err
		}
		data, err := json.MarshalIndent(rec, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
		return nil
	},
}

var pipelineLogsCmd = &cobra.Command{
	Use:   "logs <run-id> [stage]",
	Short: "Show a pipeline run's per-stage logs",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		st := state.DefaultStore()
		rec, err := pipeline.LoadRun(st.Root, args[0])
		if err != nil {
			return err
		}
		filter := ""
		if len(args) == 2 {
			filter = args[1]
		}
		matched := false
		for _, s := range rec.Stages {
			if filter != "" && s.Name != filter {
				continue
			}
			matched = true
			fmt.Printf("=== stage: %s ===\n", s.Name)
			data, err := pipeline.ReadStageLog(st.Root, rec.RunID, s.LogFile)
			if err != nil {
				return err
			}
			if len(data) == 0 {
				fmt.Println("(no log captured)")
				continue
			}
			if _, err := os.Stdout.Write(data); err != nil {
				return err
			}
		}
		if filter != "" && !matched {
			return fmt.Errorf("no stage %q in run %s", filter, args[0])
		}
		return nil
	},
}

func init() {
	pipelineRunCmd.Flags().StringVar(&pipelineContext, "context", "", "host source dir copied into the workspace (overrides the yaml context: field)")
	pipelineRunCmd.Flags().BoolVar(&pipelineKeepWorkspace, "keep-workspace", false, "keep the run's workspace dir after finishing (default removes it, keeping only run.json and logs/)")
	pipelineCmd.AddCommand(pipelineRunCmd, pipelineLsCmd, pipelineInspectCmd, pipelineLogsCmd)
	rootCmd.AddCommand(pipelineCmd)
}
