package process

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type Result struct {
	ExitCode  int
	Stdout    string
	Stderr    string
	Truncated bool
	TimedOut  bool
}

func WithTimeout(ctx context.Context, seconds int) (context.Context, context.CancelFunc) {
	if seconds == 0 {
		seconds = 120
	}
	return context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
}

func Run(ctx context.Context, cmd *exec.Cmd) (Result, error) {
	return RunLimited(ctx, cmd, 0)
}

func RunLimited(ctx context.Context, cmd *exec.Cmd, limit int) (Result, error) {
	return run(ctx, cmd, limit, false)
}

// RunGroup kills background children while the leader's PID is still reserved.
func RunGroup(ctx context.Context, cmd *exec.Cmd, limit int) (Result, error) {
	return run(ctx, cmd, limit, true)
}

func run(ctx context.Context, cmd *exec.Cmd, limit int, group bool) (Result, error) {
	cmd.WaitDelay = 500 * time.Millisecond
	var stdout, stderr Capture
	if limit > 0 {
		stdout.limit, stderr.limit = limit, limit
		stdout.stream, stderr.stream = cmd.Stdout, cmd.Stderr
		cmd.Stdout, cmd.Stderr = nil, nil
	}
	if cmd.Stdout == nil {
		cmd.Stdout = &stdout
	} else {
		cmd.Stdout = io.MultiWriter(cmd.Stdout, &stdout)
	}
	if cmd.Stderr == nil {
		cmd.Stderr = &stderr
	} else {
		cmd.Stderr = io.MultiWriter(cmd.Stderr, &stderr)
	}
	var err error
	if group {
		var mu sync.Mutex
		retired := false
		kill := func() error {
			err := killProcessGroup(cmd.Process.Pid)
			if errors.Is(err, unix.ESRCH) {
				return nil
			}
			return err
		}
		cmd.Cancel = func() error {
			mu.Lock()
			defer mu.Unlock()
			if retired {
				return nil
			}
			return kill()
		}
		if err = cmd.Start(); err != nil {
			return Result{}, err
		}
		err = waitExited(cmd.Process.Pid)
		if err != nil {
			err = fmt.Errorf("observe process group leader: %w", err)
		}
		mu.Lock()
		var cleanup error
		if err == nil {
			cleanup = kill()
		}
		retired = true
		mu.Unlock()
		if cleanup != nil {
			cleanup = fmt.Errorf("retire process group: %w", cleanup)
		}
		wait := cmd.Wait()
		if err = errors.Join(err, cleanup); err != nil {
			return Result{}, err
		}
		err = wait
	} else {
		err = cmd.Run()
	}
	if cmd.ProcessState == nil {
		return Result{}, err
	}
	code := cmd.ProcessState.ExitCode()
	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		code = 128 + int(status.Signal())
	}
	return Result{
		ExitCode: code, Stdout: stdout.String(), Stderr: stderr.String(),
		Truncated: stdout.Truncated || stderr.Truncated, TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded),
	}, nil
}
