package network

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// ParsePortMapping parses "host:container" into two port numbers.
func ParsePortMapping(s string) (int, int, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid port mapping %q (want host:container)", s)
	}
	host, err := strconv.Atoi(parts[0])
	if err != nil || host <= 0 || host > 65535 {
		return 0, 0, fmt.Errorf("invalid host port in %q", s)
	}
	ctr, err := strconv.Atoi(parts[1])
	if err != nil || ctr <= 0 || ctr > 65535 {
		return 0, 0, fmt.Errorf("invalid container port in %q", s)
	}
	return host, ctr, nil
}

// masqueradeRuleArgs builds the iptables args (after the -A/-C/-D verb) for the
// outbound NAT rule.
func masqueradeRuleArgs() []string {
	return []string{
		"-t", "nat", "POSTROUTING",
		"-s", subnetCIDR, "!", "-o", bridgeName,
		"-j", "MASQUERADE",
	}
}

// dnatRuleArgs builds the iptables args for a port-forwarding DNAT rule.
func dnatRuleArgs(hostPort int, containerIP string, containerPort int) []string {
	return []string{
		"-t", "nat", "PREROUTING",
		"-p", "tcp", "--dport", strconv.Itoa(hostPort),
		"-j", "DNAT", "--to-destination", fmt.Sprintf("%s:%d", containerIP, containerPort),
	}
}

// iptablesEnsure adds a rule only if it does not already exist (idempotent):
// `iptables -C <rule>` checks; if absent, `iptables -A <rule>` appends.
func iptablesEnsure(args []string) error {
	check := append([]string{"-C"}, args...)
	if err := exec.Command("iptables", check...).Run(); err == nil {
		return nil // already present
	}
	add := append([]string{"-A"}, args...)
	out, err := exec.Command("iptables", add...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("iptables -A %v: %w (%s)", args, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// iptablesDelete removes a rule, ignoring "rule does not exist" errors.
func iptablesDelete(args []string) error {
	del := append([]string{"-D"}, args...)
	if out, err := exec.Command("iptables", del...).CombinedOutput(); err != nil {
		// Deleting a non-existent rule returns non-zero; treat as best-effort.
		_ = out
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
