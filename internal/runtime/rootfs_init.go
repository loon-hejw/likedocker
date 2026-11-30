package runtime

import "strings"

type devNode struct {
	path         string
	major, minor uint32
}

// standardDevNodes is the minimal set of character devices a container needs
// (matches what runc/docker create). Without /dev/null, tools like `go build`
// fail.
var standardDevNodes = []devNode{
	{"/dev/null", 1, 3},
	{"/dev/zero", 1, 5},
	{"/dev/full", 1, 7},
	{"/dev/random", 1, 8},
	{"/dev/urandom", 1, 9},
	{"/dev/tty", 5, 0},
}

// devSymlinks wires the standard fd symlinks via /proc/self/fd.
var devSymlinks = map[string]string{
	"/dev/fd":     "/proc/self/fd",
	"/dev/stdin":  "/proc/self/fd/0",
	"/dev/stdout": "/proc/self/fd/1",
	"/dev/stderr": "/proc/self/fd/2",
}

// cgroup2Dir is the in-container mount point for the unified cgroup hierarchy.
const cgroup2Dir = "/sys/fs/cgroup"

// cgroup2Mounted reports whether procMounts (the contents of /proc/mounts) has
// a cgroup2 filesystem mounted at /sys/fs/cgroup.
func cgroup2Mounted(procMounts string) bool {
	for _, line := range strings.Split(procMounts, "\n") {
		f := strings.Fields(line)
		// fields: device mountpoint fstype options dump pass
		if len(f) >= 3 && f[1] == cgroup2Dir && f[2] == "cgroup2" {
			return true
		}
	}
	return false
}
