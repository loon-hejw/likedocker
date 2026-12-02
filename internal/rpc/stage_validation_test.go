package rpc

import "testing"

func TestStageWorkspaceTarget(t *testing.T) {
	for _, name := range []string{"/workspace", "/build", "/build directory"} {
		if err := (StageCommand{Args: []string{"true"}, WorkspaceAt: name, WorkingDir: name}).Validate(); err != nil {
			t.Fatalf("mount %q: %v", name, err)
		}
	}
	for _, name := range []string{"/", "/proc", "/dev", "/sys", "/run", "/cache", "/tmp", "/home", "/workspace/src", "/build/work", "/build/../src", "/build/"} {
		if err := (StageCommand{Args: []string{"true"}, WorkspaceAt: name, WorkingDir: name}).Validate(); err == nil {
			t.Errorf("accepted workspace mount %q", name)
		}
	}
	if err := (StageCommand{Args: []string{"true"}, WorkingDir: "/workspace/src"}).Validate(); err != nil {
		t.Fatalf("ordinary working directory: %v", err)
	}
}
