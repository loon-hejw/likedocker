// Package procman manages a session's resumable child processes.
package procman

import "errors"

var ErrNotFound = errors.New("process not found")
var ErrCapacity = errors.New("session process capacity reached")

type Info struct {
	ID       string `json:"process_id"`
	State    string `json:"state"`
	PTY      bool   `json:"pty"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Signal   string `json:"signal,omitempty"`
	Error    string `json:"error,omitempty"`
}

type Frame struct {
	Channel string `json:"channel"`
	Offset  int64  `json:"offset"`
	Data    []byte `json:"data"`
}

type Page struct {
	Info
	Earliest  int64   `json:"earliest"`
	Next      int64   `json:"next"`
	End       int64   `json:"end"`
	Truncated bool    `json:"truncated"`
	Frames    []Frame `json:"frames"`
}

const MaxRead = 64 << 10
const MaxHandles = 16
