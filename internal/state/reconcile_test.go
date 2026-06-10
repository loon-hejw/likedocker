package state

import (
	"os"
	"testing"
)

func TestPidAlive(t *testing.T) {
	// Our own pid is alive.
	if !pidAlive(os.Getpid()) {
		t.Error("expected own pid to be alive")
	}
	// A very high pid unlikely to exist.
	if pidAlive(2147483646) {
		t.Error("expected huge pid to be dead")
	}
}

func TestReconcileMarksDeadRunningAsExited(t *testing.T) {
	c := &Container{ID: "x", Status: StatusRunning, PID: 2147483646}
	changed := reconcile(c)
	if !changed {
		t.Error("expected reconcile to report a change")
	}
	if c.Status != StatusExited {
		t.Errorf("expected status exited, got %q", c.Status)
	}
}

func TestReconcileLeavesAliveRunning(t *testing.T) {
	c := &Container{ID: "y", Status: StatusRunning, PID: os.Getpid()}
	changed := reconcile(c)
	if changed {
		t.Error("expected no change for an alive running container")
	}
	if c.Status != StatusRunning {
		t.Errorf("expected status still running, got %q", c.Status)
	}
}

func TestReconcileIgnoresExited(t *testing.T) {
	c := &Container{ID: "z", Status: StatusExited, PID: 2147483646}
	changed := reconcile(c)
	if changed {
		t.Error("expected no change for already-exited container")
	}
}
