//go:build linux && amd64

package policy

import "golang.org/x/sys/unix"

// Unprivileged, unconditional calls from the Moby v28.0.1 default seccomp profile.
// Conditional socket and process creation rules are applied in RestrictSyscalls.
var archSyscalls = []syscallRule{
	{"access", unix.SYS_ACCESS}, {"alarm", unix.SYS_ALARM}, {"arch_prctl", unix.SYS_ARCH_PRCTL}, {"chmod", unix.SYS_CHMOD},
	{"chown", unix.SYS_CHOWN}, {"creat", unix.SYS_CREAT}, {"dup2", unix.SYS_DUP2}, {"epoll_create", unix.SYS_EPOLL_CREATE},
	{"epoll_ctl_old", unix.SYS_EPOLL_CTL_OLD}, {"epoll_wait", unix.SYS_EPOLL_WAIT}, {"epoll_wait_old", unix.SYS_EPOLL_WAIT_OLD}, {"eventfd", unix.SYS_EVENTFD},
	{"fork", unix.SYS_FORK}, {"futimesat", unix.SYS_FUTIMESAT}, {"getdents", unix.SYS_GETDENTS}, {"getpgrp", unix.SYS_GETPGRP},
	{"get_thread_area", unix.SYS_GET_THREAD_AREA}, {"inotify_init", unix.SYS_INOTIFY_INIT}, {"lchown", unix.SYS_LCHOWN}, {"link", unix.SYS_LINK},
	{"lstat", unix.SYS_LSTAT}, {"mkdir", unix.SYS_MKDIR}, {"mknod", unix.SYS_MKNOD}, {"open", unix.SYS_OPEN},
	{"pause", unix.SYS_PAUSE}, {"pipe", unix.SYS_PIPE}, {"poll", unix.SYS_POLL}, {"readlink", unix.SYS_READLINK},
	{"rename", unix.SYS_RENAME}, {"rmdir", unix.SYS_RMDIR}, {"select", unix.SYS_SELECT}, {"set_thread_area", unix.SYS_SET_THREAD_AREA},
	{"signalfd", unix.SYS_SIGNALFD}, {"stat", unix.SYS_STAT}, {"symlink", unix.SYS_SYMLINK}, {"time", unix.SYS_TIME},
	{"unlink", unix.SYS_UNLINK}, {"utime", unix.SYS_UTIME}, {"utimes", unix.SYS_UTIMES}, {"vfork", unix.SYS_VFORK},
}
