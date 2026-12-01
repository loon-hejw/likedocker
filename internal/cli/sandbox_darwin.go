package cli

import (
	"errors"
	"os"
)

func operatorUID(string) (int, error) { return os.Getuid(), nil }

func isSupervisor([]string) bool { return false }

func runSupervisor([]string) error { return errors.New("supervisor requires Linux") }

func dispatchSandboxInit([]string) bool { return false }
