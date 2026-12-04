//go:build linux && arm64

package policy

// Unprivileged, unconditional calls from the Moby v28.0.1 default seccomp profile.
// Conditional socket and process creation rules are applied in RestrictSyscalls.
var archSyscalls = []syscallRule{}
