//go:build darwin || linux

package native

import (
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/egress"
)

func (m *Manager) serveProxy(l net.Listener) *http.Server {
	var protected []string
	for _, p := range m.profiles {
		if p.Endpoint != "" {
			u, _ := url.Parse(p.Endpoint) // Open validated every profile.
			protected = append(protected, u.Hostname())
		}
	}
	server := &http.Server{Handler: egress.Policy{Protected: protected}, ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(l)
	return server
}
