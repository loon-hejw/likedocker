package egress

import (
	"context"
	"errors"
	"net"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestPublicDestinations(t *testing.T) {
	deny := []netip.Prefix{netip.MustParsePrefix("8.8.8.8/32")}
	for _, s := range []string{"0.0.0.0", "127.0.0.1", "10.0.0.1", "169.254.169.254", "100.64.0.1", "::1", "fe80::1", "fc00::1", "::ffff:10.0.0.1", "64:ff9b::a00:1", "2002:7f00:1::", "8.8.8.8"} {
		if public(netip.MustParseAddr(s), deny) {
			t.Error("unexpected public address", s)
		}
	}
	for _, s := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if !public(netip.MustParseAddr(s), deny) {
			t.Error("expected public destination", s)
		}
	}
}

func TestProxyDeniesBeforeDial(t *testing.T) {
	for _, tc := range [][2]string{{"GET", "http://127.0.0.1/"}, {"GET", "http://example.com:8080/"}, {"CONNECT", "127.0.0.1:443"}, {"CONNECT", "example.com:22"}} {
		req := httptest.NewRequest(tc[0], tc[1], nil)
		w := httptest.NewRecorder()
		(&Policy{}).ServeHTTP(w, req)
		if w.Code != 403 {
			t.Errorf("%v: status %d", tc, w.Code)
		}
	}
}

func TestNewDialRefreshesProtectedAddresses(t *testing.T) {
	ip := netip.MustParseAddr("8.8.8.8")
	var queries, interfaces int
	p := Policy{Protected: []string{"storage.test"}, Lookup: func(ctx context.Context, network, name string) ([]netip.Addr, error) {
		if name == "storage.test" {
			queries++
		}
		return []netip.Addr{ip}, nil
	}, InterfaceAddrs: func() ([]net.Addr, error) { interfaces++; return nil, nil }}
	for i := 0; i < 2; i++ {
		if _, err := p.dial(t.Context(), "tcp", "destination.test:443"); !errors.Is(err, errDenied) {
			t.Fatalf("unapproved destination: %v", err)
		}
	}
	if queries != 2 || interfaces != 2 {
		t.Errorf("protected lookups=%d interface scans=%d", queries, interfaces)
	}
}
