package cli

import (
	"errors"
	"os"
	"strconv"

	"github.com/hejw/likedocker/internal/driver"
	"github.com/hejw/likedocker/internal/driver/container/isolation"
	"github.com/hejw/likedocker/internal/driver/microvm"
	ctr "github.com/hejw/likedocker/internal/runtime"
)

func operatorUID(name string) (int, error) {
	if name == driver.MicroVM && os.Geteuid() == 0 {
		return microvm.OperatorUID()
	}
	return os.Getuid(), nil
}

func isSupervisor(args []string) bool { return len(args) > 0 && args[0] == microvm.SupervisorCommand }

func runSupervisor(args []string) error {
	if len(args) != 4 || os.Geteuid() != 0 {
		return errors.New("invalid supervisor invocation")
	}
	b, err := microvm.OpenBackend(os.Getenv("LIKEDOCKER_VM_CONFIG"), "", "")
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(args[3])
	if err != nil {
		return err
	}
	ready := os.NewFile(microvm.SupervisorReadyFD, "ready")
	if ready == nil {
		return errors.New("missing supervisor pipe")
	}
	return b.Config.Supervise(args[1], args[2], uid, ready)
}

func dispatchSandboxInit(args []string) bool {
	if len(args) == 1 && args[0] == ctr.MappingHelper {
		exitOnError(ctr.HoldMapping(), "volume mapping: ")
		return true
	}
	if len(args) > 1 && (args[0] == ctr.PayloadInit || args[0] == ctr.PayloadExec) {
		exitOnError(foregroundExit(ctr.Payload(args[1:], args[0] == ctr.PayloadInit)), "isolated process: ")
		return true
	}
	if len(args) == 1 && args[0] == isolation.LandlockCommand {
		exitOnError(isolation.LandlockInit(), "Landlock init: ")
		return true
	}
	if len(args) != 1 || args[0] != isolation.Command {
		return false
	}
	exitOnError(isolation.Init(), "sandbox init: ")
	return true
}
