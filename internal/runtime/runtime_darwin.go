package runtime

import (
	"errors"
	"os/exec"

	"github.com/hejw/likedocker/internal/state"
)

// ErrRequiresLinux is returned before a container operation touches host state.
var ErrRequiresLinux = errors.New("containers require Linux with cgroup v2. Run likedocker on a Linux host, connect to it over SSH, or use a local Lima Linux VM")

func setInitNamespaces(cmd *exec.Cmd) {
	cmd.Err = ErrRequiresLinux
}

func InitMain() error                                      { return ErrRequiresLinux }
func Run(ContainerSpec) (string, error)                    { return "", ErrRequiresLinux }
func ExecInContainer(*state.Store, string, []string) error { return ErrRequiresLinux }
func StopContainer(*state.Store, string) error             { return ErrRequiresLinux }
func RemoveContainer(*state.Store, string, bool) error     { return ErrRequiresLinux }
