package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func seedRun(t *testing.T, root, id string, created time.Time) {
	t.Helper()
	runDir := filepath.Join(root, "pipelines", id)
	if err := os.MkdirAll(runDir, 0755); err != nil {
		t.Fatal(err)
	}
	rec := RunRecord{
		RunID:     id,
		Status:    "success",
		Stages:    []StageResult{{Name: "build", ExitCode: 0, Status: "success", LogFile: "logs/00-build.log"}},
		CreatedAt: created,
	}
	if err := writeRunRecord(runDir, rec); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRunRoundTrip(t *testing.T) {
	root := t.TempDir()
	seedRun(t, root, "abc123", time.Now())
	rec, err := LoadRun(root, "abc123")
	if err != nil {
		t.Fatalf("LoadRun: %v", err)
	}
	if rec.RunID != "abc123" || len(rec.Stages) != 1 || rec.Stages[0].LogFile != "logs/00-build.log" {
		t.Errorf("unexpected record: %+v", rec)
	}
}

func TestLoadRunMissing(t *testing.T) {
	if _, err := LoadRun(t.TempDir(), "nope"); err == nil {
		t.Error("expected error loading missing run")
	}
}

func TestListRunsEmpty(t *testing.T) {
	runs, err := ListRuns(t.TempDir())
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 0 {
		t.Errorf("expected no runs, got %d", len(runs))
	}
}

func TestListRunsSkipsBad(t *testing.T) {
	root := t.TempDir()
	seedRun(t, root, "good", time.Now())
	// a subdir with no run.json should be skipped, not error
	if err := os.MkdirAll(filepath.Join(root, "pipelines", "bad"), 0755); err != nil {
		t.Fatal(err)
	}
	runs, err := ListRuns(root)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 1 || runs[0].RunID != "good" {
		t.Errorf("expected only good run, got %+v", runs)
	}
}

func TestListRunsSortedNewestFirst(t *testing.T) {
	root := t.TempDir()
	old := time.Now().Add(-time.Hour)
	seedRun(t, root, "older", old)
	seedRun(t, root, "newer", time.Now())
	runs, err := ListRuns(root)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 2 || runs[0].RunID != "newer" || runs[1].RunID != "older" {
		t.Errorf("expected newest-first, got %+v", runs)
	}
}

func TestReadStageLogMissing(t *testing.T) {
	data, err := ReadStageLog(t.TempDir(), "run", "logs/00-build.log")
	if err != nil {
		t.Fatalf("ReadStageLog: %v", err)
	}
	if data != nil {
		t.Errorf("expected nil for missing log, got %q", data)
	}
}

func TestReadStageLogPresent(t *testing.T) {
	root := t.TempDir()
	logAbs := filepath.Join(root, "pipelines", "run", "logs", "00-build.log")
	if err := os.MkdirAll(filepath.Dir(logAbs), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logAbs, []byte("hello log"), 0644); err != nil {
		t.Fatal(err)
	}
	data, err := ReadStageLog(root, "run", "logs/00-build.log")
	if err != nil {
		t.Fatalf("ReadStageLog: %v", err)
	}
	if string(data) != "hello log" {
		t.Errorf("got %q, want 'hello log'", data)
	}
}

func TestReadStageLogEmptyRel(t *testing.T) {
	// A legacy run dir exists but LogFile was empty; must not read the dir.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "pipelines", "run"), 0755); err != nil {
		t.Fatal(err)
	}
	data, err := ReadStageLog(root, "run", "")
	if err != nil {
		t.Fatalf("ReadStageLog empty rel: %v", err)
	}
	if data != nil {
		t.Errorf("expected nil for empty logRel, got %q", data)
	}
}

func TestRunReadersValidatePaths(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"", ".", "..", "../other", "nested/run", filepath.Join(root, "absolute")} {
		if _, err := LoadRun(root, id); err == nil || !strings.Contains(err.Error(), "invalid pipeline run ID") {
			t.Errorf("load run %q: %v", id, err)
		}
		if _, err := ReadStageLog(root, id, ""); err == nil || !strings.Contains(err.Error(), "invalid pipeline run ID") {
			t.Errorf("read log for run %q: %v", id, err)
		}
	}
	for _, log := range []string{".", "logs/..", "../other.log", filepath.Join(root, "absolute.log")} {
		if _, err := ReadStageLog(root, "legacy-run", log); err == nil || !strings.Contains(err.Error(), "invalid stage log path") {
			t.Errorf("read log %q: %v", log, err)
		}
	}
}
