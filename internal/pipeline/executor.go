package pipeline

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hejw/likedocker/internal/runtime"
	"github.com/hejw/likedocker/internal/state"
	"github.com/hejw/likedocker/internal/volume"
)

// StageResult records how one stage finished.
type StageResult struct {
	Name     string `json:"name"`
	ExitCode int    `json:"exit_code"`
	Status   string `json:"status"` // "success" or "failed"
}

// RunRecord is the persisted summary of a pipeline run.
type RunRecord struct {
	RunID     string        `json:"run_id"`
	Status    string        `json:"status"` // "success" or "failed"
	Stages    []StageResult `json:"stages"`
	CreatedAt time.Time     `json:"created_at"`
}

// newRunID returns a random 12-hex-char pipeline run id.
func newRunID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate run id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Execute runs every stage of the pipeline in order, sharing a workspace
// directory bind-mounted into each stage container. It aborts on the first
// stage whose command exits non-zero. A run record is persisted under
// pipelines/<run-id>/. It returns an error if any stage fails or cannot run.
func Execute(p *Pipeline) error {
	st := state.DefaultStore()

	runID, err := newRunID()
	if err != nil {
		return err
	}
	runDir := filepath.Join(st.Root, "pipelines", runID)
	workspace := filepath.Join(runDir, "workspace")
	if err := os.MkdirAll(workspace, 0755); err != nil {
		return fmt.Errorf("create workspace: %w", err)
	}

	fmt.Printf("pipeline run %s (workspace %s)\n", runID, workspace)

	rec := RunRecord{RunID: runID, Status: "success", CreatedAt: time.Now().UTC()}
	workdir := p.WorkdirOrDefault()

	for _, stage := range p.Stages {
		fmt.Printf("=== stage: %s ===\n", stage.Name)

		if len(stage.Steps) == 0 {
			return fmt.Errorf("stage %q has no steps", stage.Name)
		}

		script := "cd " + workdir + " && " + strings.Join(stage.Steps, " && ")
		spec := runtime.ContainerSpec{
			Image:  p.StageImage(stage),
			Mounts: []volume.Mount{{Source: workspace, Target: workdir}},
			Args:   []string{"/bin/sh", "-c", script},
		}

		id, runErr := runtime.Run(spec)
		code := -1
		if runErr == nil {
			if c, err := st.Load(id); err == nil && c.ExitCode != nil {
				code = *c.ExitCode
			}
			_ = runtime.RemoveContainer(st, id, true)
		}

		sr := StageResult{Name: stage.Name, ExitCode: code, Status: "success"}
		if runErr != nil || code != 0 {
			sr.Status = "failed"
			rec.Stages = append(rec.Stages, sr)
			rec.Status = "failed"
			_ = writeRunRecord(runDir, rec)
			if runErr != nil {
				return fmt.Errorf("stage %q could not run: %w", stage.Name, runErr)
			}
			return fmt.Errorf("stage %q failed (exit %d)", stage.Name, code)
		}
		rec.Stages = append(rec.Stages, sr)
	}

	if err := writeRunRecord(runDir, rec); err != nil {
		return err
	}
	fmt.Printf("pipeline %s: success (%d stages)\n", runID, len(rec.Stages))
	return nil
}

// writeRunRecord persists the run summary to pipelines/<run-id>/run.json.
func writeRunRecord(runDir string, rec RunRecord) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal run record: %w", err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "run.json"), data, 0644); err != nil {
		return fmt.Errorf("write run record: %w", err)
	}
	return nil
}
