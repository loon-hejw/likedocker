package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"syscall"

	"github.com/hejw/likedocker/sandbox/internal/wire"
)

// Run as init in the native task's private PID and network namespaces.
func proxyExec(argv []string) (int, error) {
	if os.Getpid() != 1 || os.Geteuid() != userID {
		return 1, errors.New("proxy-exec requires the native task namespace")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 1, err
	}
	defer l.Close()
	go func() {
		for {
			client, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				up, err := net.Dial("unix", wire.NativeProxySocket)
				if err != nil {
					client.Close()
					return
				}
				wire.Relay(client, up)
			}()
		}
	}()
	addr := "http://" + l.Addr().String()
	cmd := exec.Command("/usr/bin/env", append([]string{"--"}, argv...)...)
	cmd.Env = append(os.Environ(), "http_proxy="+addr, "https_proxy="+addr, "HTTP_PROXY="+addr, "HTTPS_PROXY="+addr)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	if cmd.ProcessState == nil {
		return 1, err
	}
	status := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if status.Signaled() {
		return 128 + int(status.Signal()), nil
	}
	return status.ExitStatus(), nil
}
