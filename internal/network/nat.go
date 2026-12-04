package network

import (
	"fmt"
	"strconv"
	"strings"
)

// PortMapping is a host:container TCP port forward.
type PortMapping struct {
	Host      int `json:"host"`
	Container int `json:"container"`
}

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

// Wait for the xtables lock and keep the table before the chain verb for nf_tables.
func withVerb(verb string, args []string) []string {
	out := []string{"-w", "5"}
	if len(args) >= 2 && args[0] == "-t" {
		out = append(out, args[:2]...)
		args = args[2:]
	}
	out = append(out, verb)
	return append(out, args...)
}
