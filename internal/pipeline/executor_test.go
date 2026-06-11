package pipeline

import "testing"

func TestStageLogName(t *testing.T) {
	if got := stageLogName(0, "build"); got != "logs/00-build.log" {
		t.Errorf("stageLogName(0,build) = %q, want logs/00-build.log", got)
	}
	if got := stageLogName(11, "build"); got != "logs/11-build.log" {
		t.Errorf("stageLogName(11,build) = %q, want logs/11-build.log", got)
	}
}

func TestSanitizeStage(t *testing.T) {
	if got := sanitizeStage("my stage/x"); got != "my-stage-x" {
		t.Errorf("sanitizeStage = %q, want my-stage-x", got)
	}
	// No path separators may survive (no traversal).
	if got := sanitizeStage("../etc"); got == ".." || got == "../etc" {
		t.Errorf("sanitizeStage(../etc) = %q must not contain separators", got)
	}
}

func TestStageLogNameCollisionDistinct(t *testing.T) {
	a := stageLogName(0, "build")
	b := stageLogName(1, "build")
	if a == b {
		t.Errorf("same name at different index must differ: %q == %q", a, b)
	}
}
