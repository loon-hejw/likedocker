package state

import (
	"os"
	"syscall"
)

// pidAlive reports whether a process with the given pid currently exists.
// It uses signal 0, which performs error checking without sending a signal.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// On Unix, FindProcess always succeeds; Signal(0) probes liveness.
	err = proc.Signal(syscall.Signal(0))
	return err == nil
}

// reconcile updates a container whose recorded status no longer matches reality.
// A container marked running whose process has died is re-marked exited. It
// returns true if it changed the container (caller should persist it).
func reconcile(c *Container) bool {
	if c.Status == StatusRunning && !pidAlive(c.PID) {
		c.Status = StatusExited
		return true
	}
	return false
}

// Reconcile applies reconcile to a container and persists it if changed.
func (s *Store) Reconcile(c *Container) error {
	if reconcile(c) {
		return s.Save(c)
	}
	return nil
}
