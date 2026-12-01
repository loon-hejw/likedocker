package cgroups

import (
	"testing"
)

func TestParseMemory(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"1024", 1024},
		{"1k", 1024},
		{"1K", 1024},
		{"256m", 256 * 1024 * 1024},
		{"256M", 256 * 1024 * 1024},
		{"2g", 2 * 1024 * 1024 * 1024},
		{"2G", 2 * 1024 * 1024 * 1024},
	}
	for _, c := range cases {
		got, err := parseMemory(c.in)
		if err != nil {
			t.Errorf("parseMemory(%q) error: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("parseMemory(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestParseMemoryInvalid(t *testing.T) {
	for _, in := range []string{"", "abc", "12x", "m"} {
		if _, err := parseMemory(in); err == nil {
			t.Errorf("parseMemory(%q) expected error, got nil", in)
		}
	}
}

func TestParseCPU(t *testing.T) {
	cases := []struct {
		in   string
		want string // cpu.max format: "<quota> <period>"
	}{
		{"0.5", "50000 100000"},
		{"1", "100000 100000"},
		{"2", "200000 100000"},
		{"50%", "50000 100000"},
		{"100%", "100000 100000"},
	}
	for _, c := range cases {
		got, err := parseCPU(c.in)
		if err != nil {
			t.Errorf("parseCPU(%q) error: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("parseCPU(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseCPUInvalid(t *testing.T) {
	for _, in := range []string{"", "abc", "%", "-1"} {
		if _, err := parseCPU(in); err == nil {
			t.Errorf("parseCPU(%q) expected error, got nil", in)
		}
	}
}

func TestCPUQuotaMustBeRepresentable(t *testing.T) {
	for _, s := range []string{"NaN", "Inf", "-Inf", "1e308", "0.00000001"} {
		if _, err := parseCPU(s); err == nil {
			t.Errorf("accepted quota %q", s)
		}
	}
}
