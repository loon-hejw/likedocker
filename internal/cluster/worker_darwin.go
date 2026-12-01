//go:build darwin

package cluster

import (
	"errors"
	"os"
	"runtime"

	"github.com/hejw/likedocker/internal/driver"
	"github.com/hejw/likedocker/internal/driver/local"
	"golang.org/x/sys/unix"
)

func defaultDrivers(WorkerConfig) []string { return []string{driver.Native} }
func openVM(WorkerConfig, local.Options) (nodeBackend, error) {
	return nil, errors.New("microVM worker requires Linux/KVM")
}
func hostCapacity(cfg WorkerConfig) (Report, error) {
	bytes, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return Report{}, err
	}
	free, err := unix.SysctlUint32("vm.page_free_count")
	if err != nil {
		return Report{}, err
	}
	return Report{AvailableMemory: int(uint64(free) * uint64(os.Getpagesize()) >> 20), Arch: runtime.GOARCH, CPUs: min(cfg.CPUs, runtime.NumCPU()), Memory: min(cfg.Memory, int(bytes>>20)), StartSlots: cfg.StartSlots, Live: []string{}}, nil
}
