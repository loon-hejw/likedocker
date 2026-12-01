package container

import (
	"path/filepath"
	"testing"

	"github.com/hejw/likedocker/internal/sandbox/session"
	"github.com/hejw/likedocker/internal/state"
)

func TestInspectAndListLeavePersistedStateUntouched(t *testing.T) {
	root := t.TempDir()
	m, err := session.OpenAt("", filepath.Join(root, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	st := state.NewStore(root)
	b := New(st, m)
	c := state.Container{ID: "abcdabcdabcd", Status: state.StatusRunning}
	if err := st.Save(&c); err != nil {
		t.Fatal(err)
	}
	v, err := b.Inspect(t.Context(), c.ID)
	if err != nil || v.State != state.StatusExited {
		t.Fatal(v, err)
	}
	list, err := b.List(t.Context())
	if err != nil || len(list) != 1 || list[0].State != state.StatusExited {
		t.Fatal(list, err)
	}
	saved, err := st.Load(c.ID)
	if err != nil || saved.Status != state.StatusRunning {
		t.Fatal(saved, err)
	}
}
