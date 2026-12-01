package network

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTeardownRetainsAddressUntilPortRulesAreRemoved(t *testing.T) {
	root := t.TempDir()
	ipam := NewIPAM(filepath.Join(root, "network"))
	ip, err := ipam.Allocate("test")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	ports := []PortMapping{{Host: 8080, Container: 80}}
	if err := Teardown(root, "test", "", ip, ports); err == nil {
		t.Fatal("teardown succeeded with iptables unavailable")
	}
	allocations, err := ipam.load()
	if err != nil || allocations["test"] != ip {
		t.Fatalf("lost address after failed teardown: %v %v", allocations, err)
	}
	if err := os.WriteFile(filepath.Join(bin, "iptables"), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := Teardown(root, "test", "", ip, ports); err != nil {
		t.Fatal(err)
	}
	allocations, err = ipam.load()
	if err != nil || len(allocations) != 0 {
		t.Fatalf("address still reserved after retry: %v %v", allocations, err)
	}
}
