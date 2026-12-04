package driver

import (
	"errors"
	"fmt"
)

// ApplyPolicy resolves the optional CLI resource settings against the policy before driver defaults.
func ApplyPolicy(s *Spec) error {
	p := s.Policy.Clone()
	s.Policy = p
	if p == nil {
		s.PolicyDigest = ""
		return nil
	}
	if err := p.Normalize(); err != nil {
		return err
	}
	if s.Driver == Container || s.Driver == MicroVM {
		var writableDirs []string
		bootRoot := s.Driver == MicroVM && s.Image == ""
		if bootRoot {
			writableDirs = append(writableDirs, "/var/tmp")
		}
		for _, c := range s.CacheMounts {
			writableDirs = append(writableDirs, c.Target())
		}
		alias := ""
		if s.Mode == ModeJob {
			alias = s.WorkingDir
		}
		if err := p.ValidateMasks(s.WritableRoot || bootRoot || s.Mode == ModeService, alias, writableDirs); err != nil {
			return err
		}
	}
	if s.Privileged || s.Network == NetBridge || len(s.Ports) != 0 {
		return errors.New("policy requires an isolated workload with none or egress networking")
	}
	if s.Mode == ModeService && (p.DiskGiB > 0 || p.TimeoutSeconds > 0 || p.MaxOutputBytes > 0) {
		return errors.New("classic services cannot enforce policy disk_gib, timeout_seconds or max_output_bytes")
	}
	if err := p.CheckEnv(s.Env); err != nil {
		return err
	}
	if s.Network == "" {
		s.Network = NetworkPolicy(p.Network)
	}
	if p.Network == "none" && s.Network == NetEgress {
		return errors.New("network egress exceeds policy")
	}
	if s.Network == NetNone && len(p.Secrets) > 0 {
		return errors.New("credential bindings require egress")
	}
	if s.CPUs > 0 && p.CPUs > 0 && s.CPUs > p.CPUs {
		return errors.New("cpus exceeds policy")
	}
	if s.CPUs == 0 {
		s.CPUs = p.CPUs
	}
	for _, limit := range []struct {
		name  string
		value *int
		max   int
	}{{"memory_mib", &s.MemoryMiB, p.MemoryMiB}, {"disk_gib", &s.DiskGiB, p.DiskGiB}, {"timeout_seconds", &s.TimeoutSec, p.TimeoutSeconds}} {
		if limit.max > 0 && *limit.value > limit.max {
			return fmt.Errorf("%s exceeds policy", limit.name)
		}
		if *limit.value == 0 && (limit.name != "timeout_seconds" || s.Mode == ModeJob) {
			*limit.value = limit.max
		}
	}
	if s.Driver == Native {
		if p.CPUs > 0 {
			return errors.New("native cannot enforce hard cpus")
		}
		if p.MemoryMiB > 0 {
			return errors.New("native cannot enforce hard memory_mib")
		}
		if p.PidsMax > 0 {
			return errors.New("native cannot enforce pids_max")
		}
	}
	if s.Driver == Native && p.DiskGiB > 0 {
		return fmt.Errorf("%s storage cannot enforce hard disk_gib", s.Driver)
	}
	if s.Network == "" {
		s.Network = NetNone
	}
	p.Network = string(s.Network)
	if p.CPUs > 0 {
		p.CPUs = s.CPUs
	}
	if p.MemoryMiB > 0 {
		p.MemoryMiB = s.MemoryMiB
	}
	if p.DiskGiB > 0 {
		p.DiskGiB = s.DiskGiB
	}
	if s.TimeoutSec > 0 {
		p.TimeoutSeconds = s.TimeoutSec
		if s.Mode == ModeSession {
			s.TimeoutSec = 0
		}
	}
	s.PolicyDigest = p.Digest()
	return nil
}

func (s Spec) CheckPolicy() error { return ApplyPolicy(&s) }
