package policy

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

type syscallRule struct {
	name   string
	number uint32
}

// SyscallNames lists the native unconditional workload syscalls for OCI profiles.
// Socket families and namespace creation have separate argument filters.
func SyscallNames() []string {
	names := make([]string, 0, len(commonSyscalls)+len(archSyscalls))
	for _, rules := range [][]syscallRule{commonSyscalls, archSyscalls} {
		for _, rule := range rules {
			names = append(names, rule.name)
		}
	}
	return names
}

// RestrictSyscalls installs the workload allowlist on every thread.
// Its descendants inherit the filter across clone and exec.
func RestrictSyscalls() error {
	arch := uint32(unix.AUDIT_ARCH_AARCH64)
	switch runtime.GOARCH {
	case "amd64":
		arch = unix.AUDIT_ARCH_X86_64
	case "arm64":
	default:
		return errors.New("the native Linux release supports amd64 and arm64")
	}
	const load = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
	const equal = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
	const ret = unix.BPF_RET | unix.BPF_K
	const deny = unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)
	filter := []unix.SockFilter{
		{Code: load, K: 4}, // seccomp_data.arch
		{Code: equal, K: arch, Jt: 1},
		{Code: ret, K: unix.SECCOMP_RET_KILL_PROCESS},
		{Code: load, K: 0}, // syscall number
		{Code: unix.BPF_JMP | unix.BPF_JSET | unix.BPF_K, K: 0x40000000, Jf: 1}, // x32 ABI
		{Code: ret, K: deny},
		// libc can fall back to clone, whose flags are directly inspectable.
		{Code: equal, K: unix.SYS_CLONE3, Jf: 1},
		{Code: ret, K: unix.SECCOMP_RET_ERRNO | uint32(unix.ENOSYS)},
		{Code: equal, K: unix.SYS_CLONE, Jf: 4},
		{Code: load, K: 16},
		{Code: unix.BPF_JMP | unix.BPF_JSET | unix.BPF_K, K: unix.CLONE_NEWUSER | unix.CLONE_NEWPID | unix.CLONE_NEWNS | unix.CLONE_NEWNET | unix.CLONE_NEWUTS | unix.CLONE_NEWIPC | unix.CLONE_NEWCGROUP, Jf: 1},
		{Code: ret, K: deny},
		{Code: ret, K: unix.SECCOMP_RET_ALLOW},
		{Code: equal, K: unix.SYS_SOCKET, Jt: 1},
		{Code: equal, K: unix.SYS_SOCKETPAIR, Jf: 6},
		{Code: load, K: 16},
		{Code: equal, K: unix.AF_UNIX, Jt: 3},
		{Code: equal, K: unix.AF_INET, Jt: 2},
		{Code: equal, K: unix.AF_INET6, Jt: 1},
		{Code: ret, K: deny},
		{Code: ret, K: unix.SECCOMP_RET_ALLOW},
	}
	for _, calls := range [][]syscallRule{commonSyscalls, archSyscalls} {
		for _, call := range calls {
			filter = append(filter, unix.SockFilter{Code: equal, K: call.number, Jf: 1}, unix.SockFilter{Code: ret, K: unix.SECCOMP_RET_ALLOW})
		}
	}
	filter = append(filter, unix.SockFilter{Code: ret, K: deny})

	program := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	tid, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_TSYNC, uintptr(unsafe.Pointer(&program)))
	runtime.KeepAlive(&program)
	runtime.KeepAlive(filter)
	if errno != 0 {
		return errno
	}
	if tid != 0 {
		return fmt.Errorf("seccomp synchronization failed on thread %d", tid)
	}
	return nil
}
