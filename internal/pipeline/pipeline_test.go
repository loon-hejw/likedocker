package pipeline

import "testing"

func TestParse(t *testing.T) {
	yml := `
image: alpine:latest
workdir: /workspace
shell: /busybox/sh
stages:
  - name: build
    image: golang:latest
    steps:
      - go build -o app .
  - name: test
    shell: /bin/bash
    env:
      DOCKER_CONFIG: /workspace/.docker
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
	if p.Shell != "/busybox/sh" {
		t.Errorf("Shell = %q, want /busybox/sh", p.Shell)
	}
	if p.Stages[1].Shell != "/bin/bash" {
		t.Errorf("stage1 Shell = %q, want /bin/bash", p.Stages[1].Shell)
	}
	if p.Stages[1].Env["DOCKER_CONFIG"] != "/workspace/.docker" {
		t.Errorf("stage1 Env = %v", p.Stages[1].Env)
	}
}

func TestStageShellDefault(t *testing.T) {
	p := &Pipeline{}
	if got := p.StageShell(Stage{}); got != "/bin/sh" {
		t.Errorf("default shell = %q, want /bin/sh", got)
	}
	p2 := &Pipeline{Shell: "/busybox/sh"}
	if got := p2.StageShell(Stage{}); got != "/busybox/sh" {
		t.Errorf("pipeline shell = %q, want /busybox/sh", got)
	}
	if got := p2.StageShell(Stage{Shell: "/bin/bash"}); got != "/bin/bash" {
		t.Errorf("stage override = %q, want /bin/bash", got)
	}
}

func TestStageEnv(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://proxy:1")
	stage := Stage{Env: map[string]string{"DOCKER_CONFIG": "/workspace/.docker"}}
	env := stageEnv(stage)
	has := func(kv string) bool {
		for _, e := range env {
			if e == kv {
				return true
			}
		}
		return false
	}
	if !has("HTTPS_PROXY=http://proxy:1") {
		t.Errorf("proxy not forwarded: %v", env)
	}
	if !has("DOCKER_CONFIG=/workspace/.docker") {
		t.Errorf("stage env missing: %v", env)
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

func TestParseContext(t *testing.T) {
	p, err := Parse([]byte("context: ./app\nstages:\n  - name: s\n    steps:\n      - echo hi\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if p.Context != "./app" {
		t.Errorf("Context = %q, want ./app", p.Context)
	}
}

func TestResolveContext(t *testing.T) {
	// flag overrides yaml
	if got := ResolveContext("/proj", "flagdir", "yamldir"); got != "/proj/flagdir" {
		t.Errorf("flag override = %q, want /proj/flagdir", got)
	}
	// yaml used when flag empty
	if got := ResolveContext("/proj", "", "src"); got != "/proj/src" {
		t.Errorf("yaml = %q, want /proj/src", got)
	}
	// absolute stays absolute
	if got := ResolveContext("/proj", "/abs/ctx", ""); got != "/abs/ctx" {
		t.Errorf("abs = %q, want /abs/ctx", got)
	}
	// both empty -> empty (no injection)
	if got := ResolveContext("/proj", "", ""); got != "" {
		t.Errorf("empty = %q, want empty", got)
	}
}
