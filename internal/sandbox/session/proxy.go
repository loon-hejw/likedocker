//go:build darwin || linux

package session

import (
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/hejw/likedocker/internal/egress"
	"github.com/hejw/likedocker/internal/policy"
)

func (t Task) SecurityPolicy() *policy.Policy {
	if t.Workload == nil {
		return nil
	}
	return t.Workload.Spec.Policy
}

func (m *Manager) serveProxy(l net.Listener, t Task) (*http.Server, []byte, error) {
	var protected []string
	for _, p := range m.profiles {
		if p.Endpoint != "" {
			u, _ := url.Parse(p.Endpoint) // Open validated every profile.
			protected = append(protected, u.Hostname())
		}
	}
	p := &egress.Policy{Protected: protected}
	var tenant, owner string
	if t.Workload != nil {
		tenant = t.Workload.Spec.Tenant
		owner = t.Workload.Spec.Owner
	}
	ca, err := p.Configure(t.SecurityPolicy(), tenant, owner)
	if err != nil {
		l.Close()
		return nil, nil, err
	}
	server := &http.Server{Handler: p, ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(l)
	return server, ca, nil
}
