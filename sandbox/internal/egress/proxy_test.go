package egress

import (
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
		Policy{}.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Errorf("%v: status %d", tc, w.Code)
		}
	}
}
