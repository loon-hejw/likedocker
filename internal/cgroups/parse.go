// Package cgroups manages Linux cgroup v2 resource limits for containers.
package cgroups

import (
	"fmt"
	"strconv"
	"strings"
)

// cpuPeriod is the fixed cpu.max period (microseconds) we use; quota is scaled
// against it to express fractional CPUs.
const cpuPeriod = 100000

// parseMemory converts a human-readable memory size ("256m", "2g", "1024")
// into a byte count. Suffixes k/m/g (case-insensitive) mean KiB/MiB/GiB.
func parseMemory(s string) (int64, error) {
	if s == "" {
		return 0, fmt.Errorf("empty memory value")
	}
	mult := int64(1)
	num := s
	switch s[len(s)-1] {
	case 'k', 'K':
		mult = 1024
		num = s[:len(s)-1]
	case 'm', 'M':
		mult = 1024 * 1024
		num = s[:len(s)-1]
	case 'g', 'G':
		mult = 1024 * 1024 * 1024
		num = s[:len(s)-1]
	}
	if num == "" {
		return 0, fmt.Errorf("invalid memory value %q", s)
	}
	n, err := strconv.ParseInt(num, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid memory value %q: %w", s, err)
	}
	if n <= 0 {
		return 0, fmt.Errorf("memory value must be positive: %q", s)
	}
	return n * mult, nil
}

// parseCPU converts a CPU limit ("0.5", "2", "50%") into a cpu.max value string
// "<quota> <period>". "50%" and "0.5" both mean half a CPU.
func parseCPU(s string) (string, error) {
	if s == "" {
		return "", fmt.Errorf("empty cpu value")
	}
	var cpus float64
	if strings.HasSuffix(s, "%") {
		pct, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		if err != nil {
			return "", fmt.Errorf("invalid cpu percent %q: %w", s, err)
		}
		cpus = pct / 100.0
	} else {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return "", fmt.Errorf("invalid cpu value %q: %w", s, err)
		}
		cpus = v
	}
	if cpus <= 0 {
		return "", fmt.Errorf("cpu value must be positive: %q", s)
	}
	quota := int64(cpus * float64(cpuPeriod))
	return fmt.Sprintf("%d %d", quota, cpuPeriod), nil
}
