package state

import (
	"os"
	"testing"
)

func TestReconcileMarksDeadRunningAsExited(t *testing.T) {
	c := &Container{ID: "x", Status: StatusRunning, PID: 2147483646}
	before := c.Status
	if err := Refresh(c); err != nil {
		t.Fatal(err)
	}
	changed := before != c.Status
	if !changed {
		t.Error("expected reconcile to report a change")
	}
	if c.Status != StatusExited {
		t.Errorf("expected status exited, got %q", c.Status)
	}
}

func TestReconcileLeavesAliveRunning(t *testing.T) {
	c := &Container{ID: "y", Status: StatusRunning, PID: os.Getpid()}
	before := c.Status
	if err := Refresh(c); err != nil {
		t.Fatal(err)
	}
	changed := before != c.Status
	if changed {
		t.Error("expected no change for an alive running container")
	}
	if c.Status != StatusRunning {
		t.Errorf("expected status still running, got %q", c.Status)
	}
}

func TestReconcileIgnoresExited(t *testing.T) {
	c := &Container{ID: "z", Status: StatusExited, PID: 2147483646}
	before := c.Status
	if err := Refresh(c); err != nil {
		t.Fatal(err)
	}
	changed := before != c.Status
	if changed {
		t.Error("expected no change for already-exited container")
	}
}
