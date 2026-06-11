package cmd

import (
	"os"
	"path/filepath"

	"github.com/hejw/likedocker/internal/pipeline"
	"github.com/spf13/cobra"
)

var pipelineContext string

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
		return pipeline.Execute(p)
	},
}

func init() {
	pipelineRunCmd.Flags().StringVar(&pipelineContext, "context", "", "host source dir copied into the workspace (overrides the yaml context: field)")
	pipelineCmd.AddCommand(pipelineRunCmd)
	rootCmd.AddCommand(pipelineCmd)
}
