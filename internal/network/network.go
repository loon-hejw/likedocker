package network

import (
	"fmt"
	"path/filepath"
)

// Mode values for a container's network.
const (
	ModeBridge = "bridge"
	ModeNone   = "none"
)

// Request describes the network setup a container wants.
type Request struct {
	ContainerID string
	PID         int
	Mode        string        // ModeBridge (default) or ModeNone
	Ports       []PortMapping // host->container port forwards (bridge mode only)
}

// PortMapping is a host:container TCP port forward.
type PortMapping struct {
	Host      int
	Container int
}

// Result reports what was set up, for persisting to container state and for
// teardown.
type Result struct {
	IP       string // container IP (empty for ModeNone)
	HostVeth string // host-side veth name (empty for ModeNone)
}

// Setup configures a container's network. For ModeBridge it ensures the bridge
// and NAT exist, allocates an IP, wires a veth pair, and installs any port
// mappings. For ModeNone it only brings up loopback inside the container netns.
func Setup(root string, req Request) (*Result, error) {
	if req.Mode == ModeNone {
		if err := BringUpLoopback(req.PID); err != nil {
			return nil, err
		}
		return &Result{}, nil
	}

	if err := EnsureBridge(); err != nil {
		return nil, err
	}
	if err := EnsureMasquerade(); err != nil {
		return nil, err
	}

	ipam := NewIPAM(filepath.Join(root, "network"))
	ip, err := ipam.Allocate(req.ContainerID)
	if err != nil {
		return nil, err
	}

	hostVeth, err := SetupContainerVeth(req.ContainerID, req.PID, ip)
	if err != nil {
		_ = ipam.Release(req.ContainerID)
		return nil, err
	}

	// Track installed mappings so we can roll back the whole network if a later
	// step fails — the caller treats a Setup error as "nothing was set up" and
	// does not run Teardown, so we must clean up after ourselves here.
	var added []PortMapping
	for _, p := range req.Ports {
		if err := AddPortMapping(p.Host, ip, p.Container); err != nil {
			Teardown(root, req.ContainerID, hostVeth, ip, added)
			return nil, fmt.Errorf("add port mapping %d:%d: %w", p.Host, p.Container, err)
		}
		added = append(added, p)
	}

	return &Result{IP: ip, HostVeth: hostVeth}, nil
}

// Teardown reverses Setup: removes port mappings, deletes the veth, and frees
// the IP. Best-effort — it keeps going past individual failures so a container
// can always be removed.
func Teardown(root, containerID, hostVeth, containerIP string, ports []PortMapping) {
	for _, p := range ports {
		if containerIP != "" {
			_ = RemovePortMapping(p.Host, containerIP, p.Container)
		}
	}
	if hostVeth != "" {
		_ = TeardownVeth(hostVeth)
	}
	ipam := NewIPAM(filepath.Join(root, "network"))
	_ = ipam.Release(containerID)
}
