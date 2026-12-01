// Package cgroups manages Linux cgroup v2 resource limits for containers.
package cgroups

import (
	"fmt"
	"math"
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
	if n <= 0 || n > math.MaxInt64/mult {
		return 0, fmt.Errorf("invalid positive memory size: %q", s)
	}
	return n * mult, nil
}

// parseCPU converts a CPU limit ("0.5", "2", "50%") into a cpu.max value string
// "<quota> <period>". "50%" and "0.5" both mean half a CPU.
func parseCPU(s string) (string, error) {
	cpus, err := cpuCount(s)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d %d", int64(cpus*cpuPeriod), cpuPeriod), nil
}

// SandboxLimits converts the service CLI flags to the driver resource units.
func SandboxLimits(cpu, memory string) (float64, int, error) {
	var cpus float64
	var bytes int64
	var err error
	if cpu != "" {
		cpus, err = cpuCount(cpu)
		if err != nil {
			return 0, 0, err
		}
	}
	if memory != "" {
		bytes, err = parseMemory(memory)
		if err != nil {
			return 0, 0, err
		}
		if bytes%(1<<20) != 0 {
			return 0, 0, fmt.Errorf("sandbox memory must be a whole number of MiB")
		}
	}
	return cpus, int(bytes >> 20), nil
}
func cpuCount(s string) (float64, error) {
	if s == "" {
		return 0, fmt.Errorf("empty cpu value")
	}
	var cpus float64
	if strings.HasSuffix(s, "%") {
		pct, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		if err != nil {
			return 0, fmt.Errorf("invalid cpu percent %q: %w", s, err)
		}
		cpus = pct / 100.0
	} else {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid cpu value %q: %w", s, err)
		}
		cpus = v
	}
	if cpus <= 0 {
		return 0, fmt.Errorf("cpu value must be positive: %q", s)
	}
	value := cpus * float64(cpuPeriod)
	if math.IsNaN(value) || math.IsInf(value, 0) || value >= float64(math.MaxInt64) || value < 1 {
		return 0, fmt.Errorf("unrepresentable cpu quota %q", s)
	}
	return cpus, nil
}
