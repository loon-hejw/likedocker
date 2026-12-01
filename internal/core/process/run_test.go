package process

import (
	"os/exec"
	"testing"
)

func TestSignalExitCode(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "kill -TERM $$")
	result, err := Run(t.Context(), cmd)
	if err != nil || result.ExitCode != 143 || result.TimedOut {
		t.Fatalf("signal result %+v: %v", result, err)
	}
}
