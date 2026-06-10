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

// withVerb assembles a full iptables argument list. iptables (nf_tables
// backend) requires the table specifier "-t <table>" to appear BEFORE the
// chain verb (-A/-C/-D), so if args lead with "-t <table>" we splice the verb
// in after it: e.g. ["-t","nat","POSTROUTING",...] + verb "-A" becomes
// ["-t","nat","-A","POSTROUTING",...].
func withVerb(verb string, args []string) []string {
	if len(args) >= 2 && args[0] == "-t" {
		out := make([]string, 0, len(args)+1)
		out = append(out, args[0], args[1], verb)
		out = append(out, args[2:]...)
		return out
	}
	return append([]string{verb}, args...)
}

// iptablesEnsure adds a rule only if it does not already exist (idempotent):
// `iptables -C <rule>` checks; if absent, `iptables -A <rule>` appends.
func iptablesEnsure(args []string) error {
	check := withVerb("-C", args)
	if err := exec.Command("iptables", check...).Run(); err == nil {
		return nil // already present
	}
	add := withVerb("-A", args)
	out, err := exec.Command("iptables", add...).CombinedOutput()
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
