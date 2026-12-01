package storage

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestAtomicReplacementPreservesPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "config")
	if err := WriteJSON(path, []string{"initial", "initial"}, 0700, 0600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, v := range []string{"one", "two", "three"} {
		wg.Go(func() {
			for range 12 {
				if err := WriteJSON(path, []string{v, v}, 0755, 0644); err != nil {
					t.Error(err)
					return
				}
				var pair []string
				if err := ReadJSON(path, &pair); err != nil || len(pair) != 2 || pair[0] != pair[1] {
					t.Error(pair, err)
					return
				}
			}
		})
	}
	wg.Wait()
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal(st, err)
	}
}
