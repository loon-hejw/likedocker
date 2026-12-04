// Package taskstate defines the lifecycle values persisted by sandbox backends and reported to the controller.
package taskstate

const (
	Created     = "created"
	Queued      = "queued"
	Starting    = "starting"
	Running     = "running"
	Exited      = "exited"
	Executing   = "executing"
	Pausing     = "pausing"
	Paused      = "paused"
	Resuming    = "resuming"
	Stopping    = "stopping"
	Stopped     = "stopped"
	Removing    = "removing"
	Completed   = "completed"
	Failed      = "failed"
	Deleted     = "deleted"
	Recovery    = "recovery"
	Unknown     = "unknown"
	Absent      = "absent"
	Faulted     = "faulted"
	SyncPending = "sync-pending"
)
