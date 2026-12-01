package cluster

import (
	"github.com/hejw/likedocker/internal/rpc"
)

type command struct {
	Children []string    `json:"children,omitempty"`
	Op       string      `json:"op"`
	Task     Task        `json:"task"`
	Tool     rpc.Request `json:"tool,omitempty"`
}

type observation struct {
	State  string      `json:"state"`
	Error  string      `json:"error,omitempty"`
	Result *rpc.Result `json:"result,omitempty"`
	DiskMS int64       `json:"disk_ms,omitempty"`
	BootMS int64       `json:"boot_ms,omitempty"`
}
