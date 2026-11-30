package cluster

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/wire"
)

const controllerName = "likedocker-server"
const heartbeatEvery = 5 * time.Second
const offlineAfter = 20 * time.Second

type TLSFiles struct {
	Cert string `json:"cert"`
	Key  string `json:"key"`
	CA   string `json:"ca"`
}
type Limits struct {
	User        int `json:"per_user"`
	Tenant      int `json:"per_tenant"`
	Queue       int `json:"queue"`
	IdleSeconds int `json:"idle_seconds"`
}
type ServerConfig struct {
	Listen          string               `json:"listen"`
	TLS             TLSFiles             `json:"tls"`
	Workers         map[string]string    `json:"workers"`
	Credentials     map[string]Principal `json:"credentials"`
	IdentityProxies []string             `json:"identity_proxies"`
	Limits          Limits               `json:"limits"`
}
type WorkerConfig struct {
	ID         string   `json:"id"`
	Listen     string   `json:"listen"`
	Server     string   `json:"server"`
	TLS        TLSFiles `json:"tls"`
	CPUs       int      `json:"cpus"`
	Memory     int      `json:"memory_mib"`
	StartSlots int      `json:"start_slots"`
}

func ReadConfig(path string, out any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return decode(f, out)
}
func decode(r io.Reader, v any) error {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("expected one JSON value")
	}
	return nil
}
func endpoint(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.Path == ""
}
func (f TLSFiles) config() (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(f.Cert, f.Key)
	if err != nil {
		return nil, err
	}
	pem, err := os.ReadFile(f.CA)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, errors.New("invalid cluster CA")
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}, RootCAs: roots, ClientCAs: roots}, nil
}
func client(cfg *tls.Config, name string) *http.Client {
	c := cfg.Clone()
	c.ServerName = name
	return &http.Client{
		Transport:     &http.Transport{TLSClientConfig: c, ForceAttemptHTTP2: true, DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext, TLSHandshakeTimeout: 5 * time.Second, IdleConnTimeout: 90 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
func peer(r *http.Request, name string) bool {
	return name != "" && r.TLS != nil && len(r.TLS.VerifiedChains) > 0 && r.TLS.VerifiedChains[0][0].VerifyHostname(name) == nil
}

// An integrating gateway can attest principals over mTLS. Public callers can
// also use scoped bearer credentials; forwarded identity headers alone have no authority.
func (c ServerConfig) authenticate(r *http.Request) (Principal, bool) {
	for _, name := range c.IdentityProxies {
		if peer(r, name) {
			p := Principal{Tenant: r.Header.Get("X-Likedocker-Tenant"), Owner: r.Header.Get("X-Likedocker-Owner"), Permissions: strings.Fields(r.Header.Get("X-Likedocker-Permissions"))}
			return p, p.valid()
		}
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return Principal{}, false
	}
	digest := sha256.Sum256([]byte(token))
	p, ok := c.Credentials[hex.EncodeToString(digest[:])]
	return p, ok
}
func post(ctx context.Context, c *http.Client, address string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("node protocol HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if out == nil {
		return nil
	}
	b, err := wire.ReadLimited(resp.Body, wire.MaxMessage)
	if err != nil {
		return err
	}
	return decode(bytes.NewReader(b), out)
}
func jsonReply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func serve(ctx context.Context, addr string, cfg *tls.Config, h http.Handler) error {
	srv := &http.Server{Addr: addr, TLSConfig: cfg, Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second}
	srv.BaseContext = func(net.Listener) context.Context { return ctx }
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServeTLS("", "") }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(stop); err != nil {
			_ = srv.Close()
		}
		err := <-done
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return ctx.Err()
	}
}
