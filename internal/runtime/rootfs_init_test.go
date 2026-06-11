package runtime

import "testing"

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
