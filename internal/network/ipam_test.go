package network

import (
	"path/filepath"
	"testing"
)

func TestAllocateSequential(t *testing.T) {
	ipam := NewIPAM(filepath.Join(t.TempDir(), "net"))

	ip1, err := ipam.Allocate("c1")
	if err != nil {
		t.Fatalf("Allocate c1: %v", err)
	}
	// First allocation should be .2 (.1 is the gateway).
	if ip1 != "172.18.0.2" {
		t.Errorf("first ip = %q, want 172.18.0.2", ip1)
	}

	ip2, err := ipam.Allocate("c2")
	if err != nil {
		t.Fatalf("Allocate c2: %v", err)
	}
	if ip2 != "172.18.0.3" {
		t.Errorf("second ip = %q, want 172.18.0.3", ip2)
	}
}

func TestAllocateReusesAfterRelease(t *testing.T) {
	ipam := NewIPAM(filepath.Join(t.TempDir(), "net"))

	ip1, _ := ipam.Allocate("c1")
	ip2, _ := ipam.Allocate("c2")
	if ip1 != "172.18.0.2" || ip2 != "172.18.0.3" {
		t.Fatalf("unexpected ips: %q %q", ip1, ip2)
	}

	if err := ipam.Release("c1"); err != nil {
		t.Fatalf("Release: %v", err)
	}

	// After releasing .2, the next allocation should reuse the lowest free (.2).
	ip3, _ := ipam.Allocate("c3")
	if ip3 != "172.18.0.2" {
		t.Errorf("after release, next ip = %q, want 172.18.0.2 (reused)", ip3)
	}
}

func TestAllocatePersists(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "net")
	ipam1 := NewIPAM(dir)
	ip1, _ := ipam1.Allocate("c1")

	// A fresh IPAM over the same dir must see the existing allocation and not
	// hand out the same IP.
	ipam2 := NewIPAM(dir)
	ip2, _ := ipam2.Allocate("c2")
	if ip1 == ip2 {
		t.Errorf("second IPAM reused in-use ip %q", ip2)
	}
	if ip2 != "172.18.0.3" {
		t.Errorf("second ip = %q, want 172.18.0.3", ip2)
	}
}
