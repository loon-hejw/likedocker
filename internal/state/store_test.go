package state

import (
	"path/filepath"
	"testing"
)

func TestSaveLoad(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "lib"))
	c := &Container{
		ID:       "abc123",
		Name:     "web",
		Image:    "alpine:latest",
		Cmd:      []string{"/bin/sh"},
		Status:   StatusRunning,
		PID:      4242,
		CgroupID: "abc123",
	}
	if err := s.Save(c); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := s.Load("abc123")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Name != "web" || got.Image != "alpine:latest" || got.Status != StatusRunning || got.PID != 4242 {
		t.Errorf("loaded container mismatch: %+v", got)
	}
	if len(got.Cmd) != 1 || got.Cmd[0] != "/bin/sh" {
		t.Errorf("cmd mismatch: %v", got.Cmd)
	}
}

func TestLoadMissing(t *testing.T) {
	s := NewStore(t.TempDir())
	if _, err := s.Load("nope"); err == nil {
		t.Error("expected error loading missing container")
	}
}

func TestList(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "lib"))
	for _, id := range []string{"aaa", "bbb", "ccc"} {
		if err := s.Save(&Container{ID: id, Status: StatusRunning}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 3 {
		t.Errorf("expected 3 containers, got %d", len(list))
	}
}

func TestRemove(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "lib"))
	if err := s.Save(&Container{ID: "x", Status: StatusExited}); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("x"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := s.Load("x"); err == nil {
		t.Error("expected container gone after Remove")
	}
}

func TestListEmpty(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "lib"))
	list, err := s.List()
	if err != nil {
		t.Fatalf("List on empty: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("expected 0, got %d", len(list))
	}
}
