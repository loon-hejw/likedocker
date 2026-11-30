// Package egress implements the only Internet path available to a task.
package egress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/wire"
)

var special = prefixes("0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.0.0.0/24 192.0.2.0/24 192.88.99.0/24 192.168.0.0/16 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 224.0.0.0/4 240.0.0.0/4 2001::/23 2001:db8::/32 2002::/16 3fff::/20")
var v6Global = netip.MustParsePrefix("2000::/3")
var errDenied = errors.New("destination denied")

func prefixes(s string) []netip.Prefix {
	var out []netip.Prefix
	for _, v := range strings.Fields(s) {
		out = append(out, netip.MustParsePrefix(v))
	}
	return out
}
func public(ip netip.Addr, deny []netip.Prefix) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || (ip.Is6() && !v6Global.Contains(ip)) {
		return false
	}
	for _, ranges := range [][]netip.Prefix{special, deny} {
		for _, p := range ranges {
			if p.Contains(ip) {
				return false
			}
		}
	}
	return true
}

type Policy struct {
	Deny      []netip.Prefix
	Protected []string
}

func (p Policy) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if port != "80" && port != "443" {
		return nil, errDenied
	}
	// Resolve once and dial the approved IP, including for CONNECT. Never ask a
	// second resolver or an inherited upstream proxy to choose the destination.
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	deny := append([]netip.Prefix{}, p.Deny...)
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	for _, a := range addrs {
		if prefix, e := netip.ParsePrefix(a.String()); e == nil {
			deny = append(deny, prefix)
		}
	}
	for _, name := range p.Protected {
		if strings.EqualFold(strings.TrimSuffix(host, "."), strings.TrimSuffix(name, ".")) {
			return nil, errDenied
		}
		endpoints, e := net.DefaultResolver.LookupNetIP(ctx, "ip", name)
		if e != nil {
			return nil, fmt.Errorf("resolve protected service: %w", e)
		}
		for _, ip := range endpoints {
			deny = append(deny, netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen()))
		}
	}
	for _, ip := range ips {
		if !public(ip, deny) {
			return nil, errDenied
		}
	}
	var last error = errors.New("no destination")
	for _, ip := range ips {
		c, e := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return c, nil
		}
		last = e
	}
	return nil, last
}

func proxyError(w http.ResponseWriter, err error) {
	if errors.Is(err, errDenied) {
		http.Error(w, "destination denied", http.StatusForbidden)
		return
	}
	http.Error(w, "upstream connection failed", http.StatusBadGateway)
}

func clearHop(h http.Header) {
	for _, v := range h.Values("Connection") {
		for _, k := range strings.Split(v, ",") {
			h.Del(strings.TrimSpace(k))
		}
	}
	for _, k := range []string{"Connection", "Proxy-Connection", "Proxy-Authorization", "Proxy-Authenticate", "Keep-Alive", "TE", "Trailer", "Transfer-Encoding", "Upgrade"} {
		h.Del(k)
	}
}
func (p Policy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		_, port, e := net.SplitHostPort(r.Host)
		if e != nil || port != "443" {
			http.Error(w, "HTTPS port denied", 403)
			return
		}
		up, e := p.dial(r.Context(), "tcp", r.Host)
		if e != nil {
			proxyError(w, e)
			return
		}
		c, b, e := w.(http.Hijacker).Hijack()
		if e != nil {
			up.Close()
			return
		}
		_, e = b.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		if e == nil {
			e = b.Flush()
		}
		if e != nil {
			c.Close()
			up.Close()
			return
		}
		if n := b.Reader.Buffered(); n > 0 {
			if _, e = io.CopyN(up, b.Reader, int64(n)); e != nil {
				c.Close()
				up.Close()
				return
			}
		}
		wire.Relay(c, up)
		return
	}
	if r.URL.Scheme != "http" || r.URL.Host == "" || r.URL.User != nil || (r.URL.Port() != "" && r.URL.Port() != "80") {
		http.Error(w, "expected public HTTP URL", 403)
		return
	}
	req := r.Clone(r.Context())
	req.Host = req.URL.Host
	req.RequestURI = ""
	clearHop(req.Header)
	tr := http.Transport{DialContext: p.dial, DisableKeepAlives: true, ResponseHeaderTimeout: 30 * time.Second}
	resp, e := tr.RoundTrip(req)
	if e != nil {
		proxyError(w, e)
		return
	}
	defer resp.Body.Close()
	clearHop(resp.Header)
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
