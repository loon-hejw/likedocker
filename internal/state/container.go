// Package state persists container metadata to disk so containers survive as
// manageable objects across CLI invocations (there is no daemon).
package state

import "time"

// Status values for a container's lifecycle.
const (
	StatusCreated = "created"
	StatusRunning = "running"
	StatusExited  = "exited"
	StatusStopped = "stopped"
)

// PortMapping is a host:container port pair (populated by the network milestone).
type PortMapping struct {
	Host      int `json:"host"`
	Container int `json:"container"`
}

// Mount is a bind mount source:target (populated by the volume milestone).
type Mount struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// Container is the on-disk metadata model, serialized to config.json.
type Container struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Image     string        `json:"image"`
	Cmd       []string      `json:"cmd"`
	Status    string        `json:"status"`
	PID       int           `json:"pid"`
	IP        string        `json:"ip,omitempty"`
	Ports     []PortMapping `json:"ports,omitempty"`
	Mounts    []Mount       `json:"mounts,omitempty"`
	CgroupID  string        `json:"cgroup_id,omitempty"`
	Rootfs    string        `json:"rootfs,omitempty"`
	HostVeth  string        `json:"host_veth,omitempty"`
	CreatedAt time.Time     `json:"created_at"`
	ExitCode  *int          `json:"exit_code"`
}
