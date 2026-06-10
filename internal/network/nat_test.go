package network

import (
	"reflect"
	"testing"
)

func TestParsePortMapping(t *testing.T) {
	cases := []struct {
		in        string
		host, ctr int
		wantErr   bool
	}{
		{"8080:80", 8080, 80, false},
		{"80:80", 80, 80, false},
		{"8080", 0, 0, true},
		{"a:80", 0, 0, true},
		{"8080:b", 0, 0, true},
		{"", 0, 0, true},
	}
	for _, c := range cases {
		host, ctr, err := ParsePortMapping(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParsePortMapping(%q) expected error", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParsePortMapping(%q) error: %v", c.in, err)
			continue
		}
		if host != c.host || ctr != c.ctr {
			t.Errorf("ParsePortMapping(%q) = (%d,%d), want (%d,%d)", c.in, host, ctr, c.host, c.ctr)
		}
	}
}

func TestMasqueradeRuleArgs(t *testing.T) {
	got := masqueradeRuleArgs()
	want := []string{
		"-t", "nat", "POSTROUTING",
		"-s", "172.18.0.0/16", "!", "-o", "likedocker0",
		"-j", "MASQUERADE",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("masqueradeRuleArgs = %v, want %v", got, want)
	}
}

func TestDNATRuleArgs(t *testing.T) {
	got := dnatRuleArgs(8080, "172.18.0.2", 80)
	want := []string{
		"-t", "nat", "PREROUTING",
		"-p", "tcp", "--dport", "8080",
		"-j", "DNAT", "--to-destination", "172.18.0.2:80",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("dnatRuleArgs = %v, want %v", got, want)
	}
}
