// Package network gives containers an isolated network stack: a bridge, veth
// pairs, NAT for outbound traffic, and port mapping.
package network

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
)

// Subnet and gateway for the default bridge network.
const (
	bridgeName    = "likedocker0"
	subnetCIDR    = "172.18.0.0/16"
	gatewayIP     = "172.18.0.1"
	allocStart    = 2 // first host octet to hand out (.1 is the gateway)
	allocEndOctet = 254
)

// IPAM allocates container IPs sequentially and persists allocations to disk so
// they survive across CLI invocations (there is no daemon).
type IPAM struct {
	dir string
}

// NewIPAM returns an allocator storing its state under dir/allocations.json.
func NewIPAM(dir string) *IPAM {
	return &IPAM{dir: dir}
}

func (a *IPAM) file() string {
	return filepath.Join(a.dir, "allocations.json")
}

// load reads the id->ip map. A missing file means no allocations yet.
func (a *IPAM) load() (map[string]string, error) {
	data, err := os.ReadFile(a.file())
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("read allocations: %w", err)
	}
	m := map[string]string{}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse allocations: %w", err)
	}
	return m, nil
}

func (a *IPAM) save(m map[string]string) error {
	if err := os.MkdirAll(a.dir, 0755); err != nil {
		return fmt.Errorf("create network dir: %w", err)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal allocations: %w", err)
	}
	if err := os.WriteFile(a.file(), data, 0644); err != nil {
		return fmt.Errorf("write allocations: %w", err)
	}
	return nil
}

// Allocate hands out the lowest free IP in the subnet and records it for id.
func (a *IPAM) Allocate(id string) (string, error) {
	m, err := a.load()
	if err != nil {
		return "", err
	}
	if ip, ok := m[id]; ok {
		return ip, nil // idempotent: already allocated
	}

	used := map[string]bool{}
	for _, ip := range m {
		used[ip] = true
	}

	base := net.ParseIP(gatewayIP).To4()
	for octet := allocStart; octet <= allocEndOctet; octet++ {
		candidate := net.IPv4(base[0], base[1], base[2], byte(octet)).String()
		if !used[candidate] {
			m[id] = candidate
			if err := a.save(m); err != nil {
				return "", err
			}
			return candidate, nil
		}
	}
	return "", fmt.Errorf("no free IP in subnet %s", subnetCIDR)
}

// Release frees the IP held by id. Releasing an unknown id is a no-op.
func (a *IPAM) Release(id string) error {
	m, err := a.load()
	if err != nil {
		return err
	}
	if _, ok := m[id]; !ok {
		return nil
	}
	delete(m, id)
	return a.save(m)
}

// allocatedIDs returns the container ids with allocations, sorted (test helper
// and useful for diagnostics).
func (a *IPAM) allocatedIDs() ([]string, error) {
	m, err := a.load()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}
