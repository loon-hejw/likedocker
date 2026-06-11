package pipeline

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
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
	LogFile  string `json:"log_file"`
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
//
// Unless keepWorkspace is set, the workspace directory (build artifacts, copied
// context, etc.) is removed when the run finishes — on success or failure —
// leaving only run.json and logs/ under pipelines/<run-id>/.
func Execute(p *Pipeline, keepWorkspace bool) error {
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
	if !keepWorkspace {
		// Best-effort: drop the workspace on every exit path, keeping run.json
		// and logs/ (which live under runDir, not workspace).
		defer os.RemoveAll(workspace)
	}

	if p.Context != "" {
		if err := copyTree(p.Context, workspace); err != nil {
			return fmt.Errorf("copy context into workspace: %w", err)
		}
		fmt.Printf("copied context %s into workspace\n", p.Context)
	}

	fmt.Printf("pipeline run %s (workspace %s)\n", runID, workspace)

	rec := RunRecord{RunID: runID, Status: "success", CreatedAt: time.Now().UTC()}
	workdir := p.WorkdirOrDefault()

	for i, stage := range p.Stages {
		fmt.Printf("=== stage: %s ===\n", stage.Name)

		if len(stage.Steps) == 0 {
			return fmt.Errorf("stage %q has no steps", stage.Name)
		}

		logRel := stageLogName(i, stage.Name)
		logAbs := filepath.Join(runDir, logRel)
		if err := os.MkdirAll(filepath.Dir(logAbs), 0755); err != nil {
			return fmt.Errorf("create stage log dir: %w", err)
		}
		logF, err := os.OpenFile(logAbs, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
		if err != nil {
			return fmt.Errorf("open stage log: %w", err)
		}

		script := "cd " + workdir + " && " + strings.Join(stage.Steps, " && ")
		spec := runtime.ContainerSpec{
			Image:  p.StageImage(stage),
			Mounts: []volume.Mount{{Source: workspace, Target: workdir}},
			Args:   []string{p.StageShell(stage), "-c", script},
			Env:    stageEnv(stage),
			Stdout: io.MultiWriter(os.Stdout, logF),
			Stderr: io.MultiWriter(os.Stderr, logF),
		}

		id, runErr := runtime.Run(spec)
		logF.Close()
		code := -1
		if runErr == nil {
			if c, err := st.Load(id); err == nil && c.ExitCode != nil {
				code = *c.ExitCode
			}
			_ = runtime.RemoveContainer(st, id, true)
		}

		sr := StageResult{Name: stage.Name, ExitCode: code, Status: "success", LogFile: logRel}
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
		_ = writeRunRecord(runDir, rec)
	}

	if err := writeRunRecord(runDir, rec); err != nil {
		return err
	}
	fmt.Printf("pipeline %s: success (%d stages)\n", runID, len(rec.Stages))
	return nil
}

// proxyEnvKeys are forwarded from the `pipeline run` process into every stage
// container. M9's env-merge no longer leaks the full host env, so proxy settings
// must be passed explicitly for stages that reach the network (e.g. kaniko push).
var proxyEnvKeys = []string{
	"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY",
	"https_proxy", "http_proxy", "no_proxy",
}

// stageEnv builds the explicit env for a stage: forwarded proxy vars first, then
// the stage's own env (which wins on conflict via the container's env-merge).
func stageEnv(stage Stage) []string {
	var env []string
	for _, k := range proxyEnvKeys {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	for k, v := range stage.Env {
		env = append(env, k+"="+v)
	}
	return env
}

// sanitizeStage maps any character outside [A-Za-z0-9._-] to '-', so a stage
// name is safe to use as a path component (no separators, no traversal).
func sanitizeStage(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r == '.' || r == '_' || r == '-':
			return r
		default:
			return '-'
		}
	}, name)
}

// stageLogName returns the run-dir-relative log path for a stage: a 0-based
// index prefix keeps names unique even when (sanitized) names collide.
func stageLogName(index int, name string) string {
	return filepath.Join("logs", fmt.Sprintf("%02d-%s.log", index, sanitizeStage(name)))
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
