package runtime

import (
	"debug/elf"
	"errors"
	"os"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestForegroundHelperBuild(t *testing.T) {
	exe, err := os.Open("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	defer exe.Close()
	_, _, errno := syscall.AllThreadsSyscall(unix.SYS_GETPID, 0, 0, 0)
	err = checkForegroundHelper(exe)
	if errno != 0 {
		if !errors.Is(err, errno) {
			t.Fatalf("expected thread-state preflight failure %v, got %v", errno, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if loader, err := os.Open("/bin/sh"); err == nil {
		defer loader.Close()
		binary, err := elf.NewFile(loader)
		if err != nil {
			t.Skip("system shell is not ELF")
		}
		for _, p := range binary.Progs {
			if p.Type == elf.PT_INTERP && checkForegroundHelper(loader) == nil {
				t.Fatal("accepted dynamic helper")
			}
		}
	}
}
