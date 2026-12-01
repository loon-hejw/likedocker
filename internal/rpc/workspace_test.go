package rpc

import (
	"encoding/json"
	"testing"
)

func TestWorkspaceWireCompatibility(t *testing.T) {
	if WorkspaceFilesPath != "/project-files" || OpWorkspaceEnabled != "project_enabled" || OpWorkspacePrepare != "project_prepare" {
		t.Fatal("deployed guest protocol changed")
	}
	for _, op := range []string{"workspace_save", "workspace_sync"} {
		data, err := json.Marshal(map[string]string{"op": op})
		if err != nil {
			t.Fatal(err)
		}
		var request Request
		if err = json.Unmarshal(data, &request); err != nil {
			t.Fatal(err)
		}
		if !request.IsWorkspace() || request.ValidateTool() != nil {
			t.Fatalf("legacy request failed: %+v", request)
		}
	}
}
