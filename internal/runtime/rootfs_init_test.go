package runtime

import "testing"

func TestCgroup2Mounted(t *testing.T) {
	present := "proc /proc proc rw 0 0\ncgroup2 /sys/fs/cgroup cgroup2 rw,nosuid 0 0\nsysfs /sys sysfs rw 0 0\n"
	if !cgroup2Mounted(present) {
		t.Error("expected true when /sys/fs/cgroup is cgroup2")
	}
	absent := "proc /proc proc rw 0 0\nsysfs /sys sysfs rw 0 0\n"
	if cgroup2Mounted(absent) {
		t.Error("expected false when no cgroup2 mount")
	}
	wrong := "tmpfs /sys/fs/cgroup tmpfs rw 0 0\n"
	if cgroup2Mounted(wrong) {
		t.Error("expected false for non-cgroup2 fstype at the path")
	}
}

func TestStandardDevNodes(t *testing.T) {
	want := map[string][2]uint32{
		"/dev/null": {1, 3}, "/dev/zero": {1, 5}, "/dev/full": {1, 7},
		"/dev/random": {1, 8}, "/dev/urandom": {1, 9}, "/dev/tty": {5, 0},
	}
	if len(standardDevNodes) != len(want) {
		t.Fatalf("got %d nodes, want %d", len(standardDevNodes), len(want))
	}
	for _, d := range standardDevNodes {
		w, ok := want[d.path]
		if !ok || w[0] != d.major || w[1] != d.minor {
			t.Errorf("node %s = (%d,%d) unexpected", d.path, d.major, d.minor)
		}
	}
	for _, k := range []string{"/dev/fd", "/dev/stdin", "/dev/stdout", "/dev/stderr"} {
		if _, ok := devSymlinks[k]; !ok {
			t.Errorf("missing symlink %s", k)
		}
	}
}
