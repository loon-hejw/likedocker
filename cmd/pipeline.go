package cmd

import (
	"os"

	"github.com/hejw/likedocker/internal/pipeline"
	"github.com/spf13/cobra"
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
		data, err := os.ReadFile(args[0])
		if err != nil {
			return err
		}
		p, err := pipeline.Parse(data)
		if err != nil {
			return err
		}
		return pipeline.Execute(p)
	},
}

func init() {
	pipelineCmd.AddCommand(pipelineRunCmd)
	rootCmd.AddCommand(pipelineCmd)
}
