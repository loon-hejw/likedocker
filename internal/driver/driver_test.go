package driver

import (
	"math"
	"testing"
)

func TestWorkloadDefaultsAndValidation(t *testing.T) {
	for mode, want := range map[Mode]NetworkPolicy{ModeSession: NetNone, ModeJob: NetNone, ModeService: NetBridge} {
		if got := (Spec{Mode: mode}).WithDefaults().Network; got != want {
			t.Errorf("%s default %s, want %s", mode, got, want)
		}
		if got := (Spec{Mode: mode, Network: NetEgress}).WithDefaults().Network; got != NetEgress {
			t.Errorf("lost explicit egress in %s", mode)
		}
	}
	caps := Capabilities{Modes: []Mode{ModeJob}, Networks: []NetworkPolicy{NetNone}}
	for _, c := range []struct {
		name, dir string
		cpu       float64
		valid     bool
	}{
		{Container, "/build", .5, true}, {MicroVM, "", .5, false}, {Native, "/workspace/sub", 1, true}, {Native, "/build", 1, false}, {Container, "", math.NaN(), false},
	} {
		s := Spec{Mode: ModeJob, Args: []string{"pwd"}, CPUs: c.cpu, WorkingDir: c.dir}
		if err := Validate(c.name, caps, s); (err == nil) != c.valid {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
