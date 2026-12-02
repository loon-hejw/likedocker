package safefs

import (
	"fmt"
	"path"
	"strings"
)

// WorkspaceTarget checks a mount alias, not the current directory of a process.
func WorkspaceTarget(target string) error {
	if target == "" || target == "/workspace" {
		return nil
	}
	top, _, _ := strings.Cut(strings.TrimPrefix(target, "/"), "/")
	switch top {
	case "proc", "dev", "sys", "run", "cache", "tmp", "home", "workspace":
		return fmt.Errorf("workspace cannot be mounted under /%s", top)
	}
	if target == "/" || !path.IsAbs(target) || path.Clean(target) != target || strings.ContainsRune(target, 0) || target != "/"+top {
		return fmt.Errorf("workspace mount %q must be /workspace or an independent top-level directory", target)
	}
	return nil
}
