//go:build linux || darwin

package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestExistingTaskKeepsOriginalRuntimeAndWorkspace(t *testing.T) {
	bundle := t.TempDir()
	dir := filepath.Join(bundle, "runtime")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, "sources.lock")
	if err := os.WriteFile(lock, []byte("old runtime"), 0644); err != nil {
		t.Fatal(err)
	}
	m, err := Open(bundle)
	if err != nil {
		t.Fatal(err)
	}
	const id = "0123456789abcdef01234567"
	taskDir := m.path(id)
	if err = os.Mkdir(taskDir, 0700); err != nil {
		t.Fatal(err)
	}
	// This matches persisted JSON written by an older manager.
	record := map[string]any{"id": id, "runtime": m.version, "state": "running", "storage": "local", "network": "none", "project": map[string]string{"tenant": "t", "owner": "u", "workspace_id": "draft"}}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(taskDir, "task.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	current, err := m.Running(id)
	if err != nil || current.Workspace == nil || current.Workspace.Name != "draft" {
		t.Fatalf("old workspace: %+v %v", current, err)
	}
	if err = os.WriteFile(lock, []byte("different runtime"), 0644); err != nil {
		t.Fatal(err)
	}
	newer, err := Open(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = newer.Running(id); err == nil {
		t.Fatal("accepted old task with a different runtime fingerprint")
	}
}
