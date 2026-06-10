// Package pipeline parses and executes a simple CI pipeline: ordered stages,
// each run in a container, sharing a workspace directory.
package pipeline

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Pipeline is a parsed pipeline definition.
type Pipeline struct {
	Image   string  `yaml:"image"`   // default image for stages that don't override
	Workdir string  `yaml:"workdir"` // container working dir; defaults to /workspace
	Stages  []Stage `yaml:"stages"`
}

// Stage is one ordered phase of the pipeline.
type Stage struct {
	Name  string   `yaml:"name"`
	Image string   `yaml:"image"` // optional; overrides Pipeline.Image
	Steps []string `yaml:"steps"`
}

// defaultWorkdir is used when the pipeline does not specify one.
const defaultWorkdir = "/workspace"

// Parse decodes a pipeline YAML document. It requires at least one stage.
func Parse(data []byte) (*Pipeline, error) {
	var p Pipeline
	if err := yaml.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("parse pipeline yaml: %w", err)
	}
	if len(p.Stages) == 0 {
		return nil, fmt.Errorf("pipeline has no stages")
	}
	return &p, nil
}

// StageImage returns the image a stage should use: its own override if set,
// otherwise the pipeline default.
func (p *Pipeline) StageImage(s Stage) string {
	if s.Image != "" {
		return s.Image
	}
	return p.Image
}

// WorkdirOrDefault returns the configured workdir or the default.
func (p *Pipeline) WorkdirOrDefault() string {
	if p.Workdir != "" {
		return p.Workdir
	}
	return defaultWorkdir
}
