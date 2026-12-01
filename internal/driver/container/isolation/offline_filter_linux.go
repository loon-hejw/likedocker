package isolation

import (
	"runtime"
	"unsafe"

	"github.com/hejw/likedocker/internal/policy"
	"golang.org/x/sys/unix"
)

// The offline runner shares the host PID, IPC and network namespaces.
// Install the common architecture filter first, then restrict host IPC and process control.
func installOfflineFilter() error {
	if err := policy.RestrictSyscalls(); err != nil {
		return err
	}
	const load = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
	const eq = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
	const ret = unix.BPF_RET | unix.BPF_K
	const deny = unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)
	f := []unix.SockFilter{{Code: load, K: 0}}
	blocked := []uint32{unix.SYS_SOCKET, unix.SYS_CONNECT, unix.SYS_BIND, unix.SYS_SENDMSG, unix.SYS_SENDMMSG, unix.SYS_SENDTO,
		unix.SYS_PTRACE, unix.SYS_PROCESS_VM_READV, unix.SYS_PROCESS_VM_WRITEV, unix.SYS_PIDFD_GETFD, unix.SYS_PIDFD_SEND_SIGNAL, unix.SYS_PROCESS_MADVISE, unix.SYS_PROCESS_MRELEASE,
		unix.SYS_SETPGID, unix.SYS_SETSID, unix.SYS_UNSHARE, unix.SYS_SETNS, unix.SYS_MOUNT, unix.SYS_OPEN_BY_HANDLE_AT, unix.SYS_FANOTIFY_INIT, unix.SYS_PERF_EVENT_OPEN, unix.SYS_BPF, unix.SYS_USERFAULTFD,
		unix.SYS_KEYCTL, unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY, unix.SYS_MSGGET, unix.SYS_MSGSND, unix.SYS_MSGRCV, unix.SYS_MSGCTL, unix.SYS_SHMGET, unix.SYS_SHMAT, unix.SYS_SHMCTL, unix.SYS_SEMGET, unix.SYS_SEMCTL, unix.SYS_SEMTIMEDOP,
		unix.SYS_SCHED_SETSCHEDULER, unix.SYS_SCHED_SETPARAM, unix.SYS_SCHED_SETATTR, unix.SYS_SCHED_SETAFFINITY, unix.SYS_SETPRIORITY, unix.SYS_IOPRIO_SET}
	// On ABI 6+ the kernel scopes signals to this Landlock domain.
	if LandlockABI() < 6 {
		blocked = append(blocked, unix.SYS_KILL, unix.SYS_TKILL, unix.SYS_TGKILL, unix.SYS_RT_SIGQUEUEINFO, unix.SYS_RT_TGSIGQUEUEINFO)
	}
	for _, n := range blocked {
		f = append(f, unix.SockFilter{Code: eq, K: n, Jf: 1}, unix.SockFilter{Code: ret, K: deny})
	}
	// prlimit64 for self is used by glibc at startup. Only allow PID zero.
	f = append(f, unix.SockFilter{Code: eq, K: unix.SYS_PRLIMIT64, Jf: 3}, unix.SockFilter{Code: load, K: 16}, unix.SockFilter{Code: eq, K: 0, Jt: 1}, unix.SockFilter{Code: ret, K: deny})
	f = append(f, unix.SockFilter{Code: ret, K: unix.SECCOMP_RET_ALLOW})
	prog := unix.SockFprog{Len: uint16(len(f)), Filter: &f[0]}
	err := unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&prog)), 0, 0)
	runtime.KeepAlive(f)
	return err
}
