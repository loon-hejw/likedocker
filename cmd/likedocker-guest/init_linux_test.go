package main

import (
	"slices"
	"testing"
)

func TestShutdownMountOrder(t *testing.T) {
	const mounts = `
1 0 0:1 / / rw - ext4 /dev/vda rw
2 1 0:2 / /run/likedocker-workload rw - ext4 /dev/vdb ro
3 1 0:3 / /run/likedocker-merged rw - overlay overlay rw
4 1 0:4 / /run/likedocker-caches/task/npm rw - ext4 /dev/vdc rw
5 1 0:4 / /run/likedocker-caches/task rw - ext4 /dev/vdc rw
6 3 0:5 / /run/likedocker-merged/home/work\040files rw - tmpfs tmpfs rw
7 1 0:6 / /run/likedocker-dependency-cache rw - ext4 /dev/vdc rw
8 1 0:7 / /run/likedocker-caches-old rw - tmpfs tmpfs rw
`
	want := []string{mergedImage + "/home/work files", mergedImage, imageMount, guestCacheBase, "/run/likedocker-caches/task/npm", "/run/likedocker-caches/task"}
	if got := shutdownMounts(mounts); !slices.Equal(got, want) {
		t.Fatalf("shutdown order %v", got)
	}
}
