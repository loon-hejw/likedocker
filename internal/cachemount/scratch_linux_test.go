package cachemount

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFormattedDiskFitsCacheMounts(t *testing.T) {
	if os.Getenv("LIKEDOCKER_TEST_CACHE_MOUNT") == "" {
		t.Skip("requires a configured host cache filesystem")
	}
	var mounts []Mount
	for _, tool := range []string{"pip", "npm", "gomod"} {
		mounts = append(mounts, Mount{Tool: tool, Mode: "locked"})
		p, err := Plan(mounts)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		tree := filepath.Join(dir, "tree")
		if err := os.Mkdir(tree, 0700); err != nil {
			t.Fatal(err)
		}
		cleanup, err := mountScratch(t.Context(), dir, tree, p)
		if err != nil {
			t.Fatalf("%d mounts: %v", len(mounts), err)
		}
		if err := cleanup(); err != nil {
			t.Fatal(err)
		}
	}
}
