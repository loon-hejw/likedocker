package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// pipelinesDir returns <root>/pipelines.
func pipelinesDir(root string) string {
	return filepath.Join(root, "pipelines")
}

// LoadRun reads the run record for runID under root.
func LoadRun(root, runID string) (*RunRecord, error) {
	path := filepath.Join(pipelinesDir(root), runID, "run.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("load run %q: %w", runID, err)
	}
	var rec RunRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, fmt.Errorf("parse run %q: %w", runID, err)
	}
	return &rec, nil
}

// ListRuns returns all pipeline runs, newest first. A missing pipelines dir
// yields no runs and no error. Subdirs without a valid run.json are skipped.
func ListRuns(root string) ([]*RunRecord, error) {
	entries, err := os.ReadDir(pipelinesDir(root))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("list runs: %w", err)
	}
	var out []*RunRecord
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		rec, err := LoadRun(root, e.Name())
		if err != nil {
			continue // skip dirs without a valid run.json
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// ReadStageLog returns the bytes of a stage log (logRel is the run-dir-relative
// path stored in StageResult.LogFile). A missing file yields nil, nil.
func ReadStageLog(root, runID, logRel string) ([]byte, error) {
	if logRel == "" {
		return nil, nil
	}
	path := filepath.Join(pipelinesDir(root), runID, logRel)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read stage log: %w", err)
	}
	return data, nil
}
