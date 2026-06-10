package pipeline

import "testing"

func TestParse(t *testing.T) {
	yml := `
image: alpine:latest
workdir: /workspace
stages:
  - name: build
    image: golang:latest
    steps:
      - go build -o app .
  - name: test
    steps:
      - ./app --version
      - echo done
`
	p, err := Parse([]byte(yml))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if p.Image != "alpine:latest" {
		t.Errorf("Image = %q", p.Image)
	}
	if p.Workdir != "/workspace" {
		t.Errorf("Workdir = %q", p.Workdir)
	}
	if len(p.Stages) != 2 {
		t.Fatalf("expected 2 stages, got %d", len(p.Stages))
	}
	if p.Stages[0].Name != "build" || p.Stages[0].Image != "golang:latest" {
		t.Errorf("stage0 = %+v", p.Stages[0])
	}
	if len(p.Stages[0].Steps) != 1 || p.Stages[0].Steps[0] != "go build -o app ." {
		t.Errorf("stage0 steps = %v", p.Stages[0].Steps)
	}
	if len(p.Stages[1].Steps) != 2 {
		t.Errorf("stage1 steps = %v", p.Stages[1].Steps)
	}
}

func TestStageImageDefault(t *testing.T) {
	p := &Pipeline{Image: "alpine:latest"}
	stage := Stage{Name: "s", Image: ""}
	if got := p.StageImage(stage); got != "alpine:latest" {
		t.Errorf("StageImage(no override) = %q, want alpine:latest", got)
	}
	stage2 := Stage{Name: "s", Image: "golang:latest"}
	if got := p.StageImage(stage2); got != "golang:latest" {
		t.Errorf("StageImage(override) = %q, want golang:latest", got)
	}
}

func TestWorkdirDefault(t *testing.T) {
	p := &Pipeline{} // no workdir
	if got := p.WorkdirOrDefault(); got != "/workspace" {
		t.Errorf("WorkdirOrDefault = %q, want /workspace", got)
	}
	p2 := &Pipeline{Workdir: "/build"}
	if got := p2.WorkdirOrDefault(); got != "/build" {
		t.Errorf("WorkdirOrDefault = %q, want /build", got)
	}
}

func TestParseInvalid(t *testing.T) {
	// No stages is an error.
	if _, err := Parse([]byte("image: alpine:latest\n")); err == nil {
		t.Error("expected error for pipeline with no stages")
	}
	// Malformed YAML.
	if _, err := Parse([]byte("image: [unclosed")); err == nil {
		t.Error("expected error for malformed YAML")
	}
}
