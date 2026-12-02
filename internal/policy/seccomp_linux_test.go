//go:build linux && (amd64 || arm64)

package policy

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestResidentPrivilegeDrop(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires CAP_SETPCAP")
	}
	if _, _, errno := syscall.AllThreadsSyscall(unix.SYS_GETPID, 0, 0, 0); errno != 0 {
		t.Skip("requires the static helper build")
	}
	const child = "LIKEDOCKER_TEST_RESIDENT_CHILD"
	if os.Getenv(child) != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestResidentPrivilegeDrop$")
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	runtime.LockOSThread()
	if err := DropProcessPrivileges(); err != nil {
		t.Fatal(err)
	}
	if err := RestrictSyscalls(); err != nil {
		t.Fatal(err)
	}
	dumpable, err := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0)
	if err != nil || dumpable != 0 {
		t.Fatalf("dumpable=%d: %v", dumpable, err)
	}
}

func TestSeccompDefaultAction(t *testing.T) {
	// Install the irreversible filter in a child dedicated to this test.
	const helper = "LIKEDOCKER_TEST_SECCOMP_CHILD"
	if os.Getenv(helper) != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSeccompDefaultAction$")
		cmd.Env = append(os.Environ(), helper+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("filtered process: %s: %v", out, err)
		}
		return
	}
	runtime.LockOSThread()
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := RestrictSyscalls(); err != nil {
		t.Fatal(err)
	}
	sockets, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range sockets {
		unix.Close(fd)
	}
	if err = unix.Unshare(0); !errors.Is(err, unix.EPERM) {
		t.Fatal("unshare should be denied", err)
	}
	// An unassigned syscall goes through the same default as new kernel APIs.
	_, _, errno := unix.RawSyscall(0x3ffffffe, 0, 0, 0)
	if errno != unix.EPERM {
		t.Fatal("unexpected default action", errno)
	}
}
