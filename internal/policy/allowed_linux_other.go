//go:build linux && !amd64 && !arm64

package policy

var commonSyscalls, archSyscalls []syscallRule
