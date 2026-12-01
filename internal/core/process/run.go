package process

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"syscall"
	"time"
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
	err := cmd.Run()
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
