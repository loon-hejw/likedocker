package state

import (
	"errors"
	"os"
	"syscall"
)

// Refresh updates the in-memory status used by listing and inspection.
func Refresh(c *Container) error {
	if c.Status != StatusRunning {
		return nil
	}
	if c.PID <= 0 {
		c.Status = StatusExited
		return nil
	}
	err := syscall.Kill(c.PID, 0)
	switch {
	case err == nil, errors.Is(err, syscall.EPERM):
		return nil
	case errors.Is(err, syscall.ESRCH), errors.Is(err, os.ErrProcessDone):
		c.Status = StatusExited
		return nil
	default:
		return err
	}
}

func (s *Store) Reconcile(c *Container) error {
	before := c.Status
	if err := Refresh(c); err != nil {
		return err
	}
	if c.Status != before {
		return s.Save(c)
	}
	return nil
}
