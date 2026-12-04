package network

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// iptablesEnsure adds a rule only if it does not already exist (idempotent):
// `iptables -C <rule>` checks; if absent, `iptables -A <rule>` appends.
func iptablesEnsure(args []string) error {
	check := withVerb("-C", args)
	out, err := exec.Command("iptables", check...).CombinedOutput()
	if err == nil {
		return nil // already present
	}
	// A missing rule returns 1. A lock timeout is a resource error (4).
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return fmt.Errorf("iptables -C %v: %w (%s)", args, err, strings.TrimSpace(string(out)))
	}
	add := withVerb("-A", args)
	out, err = exec.Command("iptables", add...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("iptables -A %v: %w (%s)", args, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// iptablesDelete removes a rule, ignoring "rule does not exist" errors.
func iptablesDelete(args []string) error {
	del := withVerb("-D", args)
	if out, err := exec.Command("iptables", del...).CombinedOutput(); err != nil {
		// Deleting a non-existent rule returns non-zero; treat as best-effort.
		if !strings.Contains(string(out), "Bad rule") && !strings.Contains(string(out), "does a matching rule exist") {
			return fmt.Errorf("delete iptables rule: %w (%s)", err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// EnsureMasquerade installs the outbound NAT rule if absent.
func EnsureMasquerade() error {
	return iptablesEnsure(masqueradeRuleArgs())
}

// AddPortMapping installs a DNAT rule forwarding hostPort to containerIP:containerPort.
func AddPortMapping(hostPort int, containerIP string, containerPort int) error {
	return iptablesEnsure(dnatRuleArgs(hostPort, containerIP, containerPort))
}

// RemovePortMapping removes a previously installed DNAT rule (best-effort).
func RemovePortMapping(hostPort int, containerIP string, containerPort int) error {
	return iptablesDelete(dnatRuleArgs(hostPort, containerIP, containerPort))
}
