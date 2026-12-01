package isolation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/hejw/likedocker/internal/cgroups"
	"github.com/hejw/likedocker/internal/core/process"
	"golang.org/x/sys/unix"
)

const LandlockCommand = "__sandbox_landlock"

func LandlockABI() int {
	v, _, err := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if err != 0 {
		return 0
	}
	return int(v)
}

type grant struct {
	path  string
	write bool
}

const readRights = unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR | unix.LANDLOCK_ACCESS_FS_EXECUTE
const fileWrite = unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE
const dirWrite = fileWrite | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE | unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_SYM | unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_REFER

func restrictFiles(grants []grant, offline bool) error {
	abi := LandlockABI()
	if abi < 3 {
		return errors.New("Landlock process isolation requires filesystem ABI 3 or later")
	}
	attr := unix.LandlockRulesetAttr{Access_fs: readRights | dirWrite | unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK}
	size := uintptr(8)
	if offline && abi >= 4 {
		attr.Access_net = unix.LANDLOCK_ACCESS_NET_BIND_TCP | unix.LANDLOCK_ACCESS_NET_CONNECT_TCP
		size = 16
	}
	if offline && abi >= 6 {
		attr.Scoped = unix.LANDLOCK_SCOPE_SIGNAL | unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
		size = 24
	}
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), size, 0)
	if errno != 0 {
		return errno
	}
	defer unix.Close(int(fd))
	for _, g := range grants {
		f, err := unix.Open(g.path, unix.O_PATH|unix.O_CLOEXEC, 0)
		if err != nil {
			return fmt.Errorf("Landlock grant %s: %w", g.path, err)
		}
		rights := uint64(readRights)
		if g.write {
			rights |= dirWrite
		}
		var st unix.Stat_t
		err = unix.Fstat(f, &st)
		if err == nil {
			if st.Mode&unix.S_IFMT != unix.S_IFDIR {
				rights &= unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_EXECUTE | fileWrite
			}
			rule := unix.LandlockPathBeneathAttr{Allowed_access: rights, Parent_fd: int32(f)}
			_, _, e := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, fd, unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
			if e != 0 {
				err = e
			}
		}
		unix.Close(f)
		if err != nil {
			return fmt.Errorf("Landlock grant %s: %w", g.path, err)
		}
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	_, _, errno = unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func RunLandlock(ctx context.Context, c Config, group *os.File, stdin io.Reader, stdout, stderr io.Writer) (process.Result, error) {
	if os.Geteuid() == 0 || c.ImageRoot != "" || c.ProxySocket != "" || len(c.CacheMounts) != 0 {
		return process.Result{}, errors.New("Landlock process mode requires an unprivileged offline bundle without mounts")
	}
	if group == nil {
		c.ProcessLimit = cgroups.DefaultPidsMax
	}
	data, err := json.Marshal(c)
	if err != nil {
		return process.Result{}, err
	}
	sub := exec.CommandContext(ctx, "/proc/self/exe", LandlockCommand)
	sub.Env = []string{"LIKEDOCKER_SANDBOX_INIT=" + string(data)}
	sub.Stdin, sub.Stdout, sub.Stderr = stdin, stdout, stderr
	sub.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Pdeathsig: syscall.SIGKILL}
	if group != nil {
		sub.SysProcAttr.UseCgroupFD = true
		sub.SysProcAttr.CgroupFD = int(group.Fd())
	}
	kill := func() error {
		err := unix.Kill(-sub.Process.Pid, unix.SIGKILL)
		if errors.Is(err, unix.ESRCH) {
			return nil
		}
		return err
	}
	sub.Cancel = kill
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	res, err := process.RunLimited(ctx, sub, c.OutputLimit)
	if sub.Process != nil {
		err = errors.Join(err, kill())
	}
	return res, err
}

func mappedPath(s string, c Config) string {
	for _, p := range [][2]string{{"/workspace", c.Workspace}, {"/home/sandbox", c.Home}, {"/tmp", c.Temp}, {"/usr", filepath.Join(c.BundleRoot, "usr")}, {"/bin", filepath.Join(c.BundleRoot, "usr/bin")}} {
		if s == p[0] || strings.HasPrefix(s, p[0]+"/") {
			return filepath.Join(p[1], strings.TrimPrefix(s, p[0]))
		}
	}
	return s
}
func LandlockInit() error {
	runtime.LockOSThread()
	if os.Geteuid() == 0 {
		return errors.New("Landlock offline tasks require an unprivileged account")
	}
	var c Config
	if err := json.Unmarshal([]byte(os.Getenv("LIKEDOCKER_SANDBOX_INIT")), &c); err != nil {
		return err
	}
	if len(c.Args) == 0 || c.ImageRoot != "" || c.ProxySocket != "" {
		return errors.New("invalid offline process request")
	}
	if c.WorkingDir != "/workspace" && !strings.HasPrefix(c.WorkingDir, "/workspace/") {
		return errors.New("Landlock workdir must be in /workspace")
	}
	var err error
	c.Workspace, err = filepath.EvalSymlinks(c.Workspace)
	if err != nil {
		return err
	}
	grants := []grant{{c.BundleRoot, false}, {c.Workspace, true}, {c.Home, true}, {c.Temp, true}}
	// ELF and script interpreters use the host ABI and absolute shebang paths.
	for _, s := range []string{"/usr/lib", "/lib64", "/bin/sh", "/bin/bash", "/usr/bin/env", "/etc/ld.so.cache", "/etc/os-release", "/etc/debian_version", "/etc/mime.types", "/dev/null", "/dev/zero", "/dev/urandom", "/dev/random"} {
		target, err := filepath.EvalSymlinks(s)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		grants = append(grants, grant{target, strings.HasPrefix(s, "/dev/")})
	}
	for _, v := range c.DenyRead {
		name := mappedPath(v, c)
		for _, g := range grants {
			// Landlock grants entire subtrees. Refuse a deny exception inside a granted ancestor.
			if name == g.path || name == "/" || strings.HasPrefix(name, g.path+"/") || strings.HasPrefix(g.path, name+"/") {
				return fmt.Errorf("Landlock process mode cannot enforce deny_read %q within a required grant", v)
			}
		}
	}
	if err := os.Chdir(mappedPath(c.WorkingDir, c)); err != nil {
		return err
	}
	os.Clearenv()
	for _, v := range c.Env {
		k, val, ok := strings.Cut(v, "=")
		if ok {
			if err := os.Setenv(k, val); err != nil {
				return err
			}
		}
	}
	for _, k := range []string{"HOME", "TMPDIR", "VIRTUAL_ENV", "SHELL"} {
		if err := os.Setenv(k, mappedPath(os.Getenv(k), c)); err != nil {
			return err
		}
	}
	search := strings.Split(os.Getenv("PATH"), ":")
	for i := range search {
		search[i] = mappedPath(search[i], c)
	}
	if err := os.Setenv("PATH", strings.Join(search, ":")); err != nil {
		return err
	}
	arch := "aarch64"
	if runtime.GOARCH == "amd64" {
		arch = "x86_64"
	}
	if err := os.Setenv("LD_LIBRARY_PATH", filepath.Join("/usr/lib", arch+"-linux-gnu")+":"+filepath.Join(c.BundleRoot, "usr/lib", arch+"-linux-gnu")); err != nil {
		return err
	}
	program, err := exec.LookPath(mappedPath(c.Args[0], c))
	if err != nil {
		return err
	}
	if c.ProcessLimit > 0 {
		var limit unix.Rlimit
		if err = unix.Getrlimit(unix.RLIMIT_NPROC, &limit); err != nil {
			return err
		}
		limit.Max = min(limit.Max, c.ProcessLimit)
		limit.Cur = min(limit.Cur, limit.Max)
		if err = unix.Setrlimit(unix.RLIMIT_NPROC, &limit); err != nil {
			return err
		}
	}
	if err = restrictFiles(grants, true); err != nil {
		return err
	}
	if err = installOfflineFilter(); err != nil {
		return err
	}
	c.Args[0] = program
	return unix.Exec(program, c.Args, os.Environ())
}
