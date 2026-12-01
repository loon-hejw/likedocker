package driver

// WarmSource removes claim-specific bindings while preserving the template's paid
// resources, immutable image, runtime restrictions and prepared cache mount points.
func (s Spec) WarmSource() Spec {
	if len(s.CacheMounts) > 0 && s.CacheProject == "" {
		s.CacheProject = WarmPoolTenant
	}
	s.Tenant, s.Owner, s.Workspace = WarmPoolTenant, "pool", nil
	if s.Policy != nil {
		p := *s.Policy
		p.Secrets = nil
		s.Policy = &p
		s.PolicyDigest = p.Digest()
	}
	return s
}
