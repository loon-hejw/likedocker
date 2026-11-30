package runtime

import (
	"syscall"
	"testing"
)

func TestBuildInitCommandSetsNamespaceFlags(t *testing.T) {
	cmd := buildInitCommand(ContainerSpec{Args: []string{"/bin/true"}}, "", nil)
	const required = syscall.CLONE_NEWUTS | syscall.CLONE_NEWPID | syscall.CLONE_NEWNS | syscall.CLONE_NEWNET
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.Cloneflags&required != required {
		t.Fatalf("init command missing namespaces: %+v", cmd.SysProcAttr)
	}
}
