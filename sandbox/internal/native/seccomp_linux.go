package native

import (
	"encoding/binary"
	"errors"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

// A private netns isolates IP, but protocols such as vsock can reach outside it.
// Give the task Unix and IP sockets; disable alternate ABIs and io_uring socket operations.
func socketFilter() (*os.File, error) {
	arch := uint32(unix.AUDIT_ARCH_AARCH64)
	switch runtime.GOARCH {
	case "amd64":
		arch = unix.AUDIT_ARCH_X86_64
	case "arm64":
	default:
		return nil, errors.New("the native Linux release supports amd64 and arm64")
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
		{Code: equal, K: unix.SYS_IO_URING_SETUP, Jf: 1},
		{Code: ret, K: deny},
		{Code: equal, K: unix.SYS_SOCKET, Jt: 2},
		{Code: equal, K: unix.SYS_SOCKETPAIR, Jt: 1},
		{Code: ret, K: unix.SECCOMP_RET_ALLOW},
		{Code: load, K: 16}, // low 32 bits of the socket domain (both release architectures are LE)
		{Code: equal, K: unix.AF_UNIX, Jt: 3},
		{Code: equal, K: unix.AF_INET, Jt: 2},
		{Code: equal, K: unix.AF_INET6, Jt: 1},
		{Code: ret, K: deny},
		{Code: ret, K: unix.SECCOMP_RET_ALLOW},
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	err = errors.Join(binary.Write(w, binary.LittleEndian, filter), w.Close())
	if err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}
