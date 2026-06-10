package cgroups

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCgroupPath(t *testing.T) {
	cg := &Cgroup{root: "/sys/fs/cgroup/likedocker", id: "abc123"}
	if got := cg.path(); got != "/sys/fs/cgroup/likedocker/abc123" {
		t.Errorf("path = %q", got)
	}
	if got := cg.file("memory.max"); got != "/sys/fs/cgroup/likedocker/abc123/memory.max" {
		t.Errorf("file = %q", got)
	}
}

// TestCgroupLifecycle exercises real cgroup creation; requires root + cgroup v2.
func TestCgroupLifecycle(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root")
	}
	if _, err := os.Stat("/sys/fs/cgroup/cgroup.controllers"); err != nil {
		t.Skip("requires cgroup v2")
	}

	// Use a temporary id under the real hierarchy.
	cg, err := New("liketest-" + filepath.Base(t.TempDir()))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer cg.Delete()

	if _, err := os.Stat(cg.path()); err != nil {
		t.Fatalf("cgroup dir not created: %v", err)
	}

	if err := cg.SetMemory("64m"); err != nil {
		t.Errorf("SetMemory: %v", err)
	}
	data, err := os.ReadFile(cg.file("memory.max"))
	if err != nil {
		t.Errorf("read memory.max: %v", err)
	}
	if got := string(data); got != "67108864\n" {
		t.Errorf("memory.max = %q, want 67108864", got)
	}
}
