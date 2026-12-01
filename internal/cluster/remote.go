package cluster

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/hejw/likedocker/internal/core/id"
	"github.com/hejw/likedocker/internal/core/taskstate"
	"github.com/hejw/likedocker/internal/driver"
	"github.com/hejw/likedocker/internal/rpc"
)

// Remote submits one scheduled job per Pipeline stage. The coordinator owns
// the run record, logs and workspace even when consecutive stages land on different nodes.
type Remote struct {
	driver  string
	http    *http.Client
	url     string
	headers http.Header
}

func OpenRemote(name, address, token string, files TLSFiles) (*Remote, error) {
	if name != driver.Container && name != driver.MicroVM && name != driver.Native {
		return nil, fmt.Errorf("unknown remote driver %q", name)
	}
	if !endpoint(address) || token == "" {
		return nil, errors.New("remote pipeline requires an HTTPS controller and LIKEDOCKER_TOKEN")
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	serverName := "" // The system trust store verifies the hostname from address.
	if files.CA != "" {
		data, err := os.ReadFile(files.CA)
		if err != nil {
			return nil, err
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(data) {
			return nil, errors.New("invalid controller CA")
		}
		config.RootCAs = roots
		serverName = controllerName
	}
	if files.Cert != "" || files.Key != "" {
		cert, err := tls.LoadX509KeyPair(files.Cert, files.Key)
		if err != nil {
			return nil, err
		}
		config.Certificates = []tls.Certificate{cert}
	}
	return &Remote{driver: name, http: client(config, serverName), url: address + "/v1/sandboxes", headers: http.Header{"Authorization": []string{"Bearer " + token}}}, nil
}

func (c *Remote) Name() string { return c.driver }

func (c *Remote) Close() { c.http.CloseIdleConnections() }

func (c *Remote) request(ctx context.Context, method, address, key string, in any) (Task, error) {
	var t Task
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return t, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return t, err
	}
	req.Header = c.headers.Clone()
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return t, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return t, fmt.Errorf("controller HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&t)
	return t, err
}

func (c *Remote) wait(ctx context.Context, address, want string) error {
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		t, err := c.request(ctx, http.MethodGet, address, "", nil)
		if err != nil {
			return err
		}
		if t.State == want {
			return nil
		}
		switch t.State {
		case taskstate.Deleted, taskstate.Failed, taskstate.Completed, taskstate.Stopped:
			return fmt.Errorf("remote stage %s: %s %s", t.ID, t.State, t.Failure)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func (c *Remote) RunJob(ctx context.Context, s driver.Spec, streams driver.JobIO) (code int, err error) {
	stage := rpc.StageCommand{Stdin: streams.Stdin, Args: s.Args, WorkingDir: s.WorkingDir, Env: s.Env, Timeout: s.TimeoutSec}
	if err = stage.Validate(); err != nil {
		return -1, err
	}
	spec := Spec{CacheMounts: s.CacheMounts, CacheProject: s.CacheProject, Policy: s.Policy, WorkingDir: s.WorkingDir, Driver: c.driver, Image: s.Image, Kind: "stage", Storage: s.Storage, CPUs: 1, Memory: 512, Disk: 3, Args: s.Args, Timeout: s.TimeoutSec, Network: s.Network}
	if s.CPUs != 0 {
		spec.CPUs = s.CPUs
	}
	if s.MemoryMiB > 0 {
		spec.Memory = s.MemoryMiB
	}
	if s.DiskGiB > 0 {
		spec.Disk = s.DiskGiB
		spec.DiskQuota = spec.backend() == driver.Container
	}
	if spec.Storage == "" && spec.backend() == driver.MicroVM {
		spec.Storage = "nfs"
	}
	if s.Policy != nil {
		if s.CPUs == 0 && s.Policy.CPUs > 0 {
			spec.CPUs = s.Policy.CPUs
		}
		if s.MemoryMiB == 0 && s.Policy.MemoryMiB > 0 {
			spec.Memory = s.Policy.MemoryMiB
		}
		if s.DiskGiB == 0 && s.Policy.DiskGiB > 0 {
			spec.Disk = s.Policy.DiskGiB
		}
	}
	if err = spec.normalize(Principal{}); err != nil {
		return -1, err
	}
	key, err := id.New()
	if err != nil {
		return -1, err
	}
	t, err := c.request(ctx, http.MethodPost, c.url, key, spec)
	if err != nil {
		return -1, err
	}
	if !id.Valid(t.ID) {
		return -1, errors.New("controller returned an invalid stage ID")
	}
	stage.Timeout = t.Spec.Timeout
	address := c.url + "/" + t.ID
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		_, e := c.request(cleanup, http.MethodDelete, address, "", nil)
		if e == nil {
			e = c.wait(cleanup, address, taskstate.Deleted)
		}
		if e != nil {
			err = errors.Join(err, fmt.Errorf("retire remote stage %s: %w", t.ID, e))
		}
	}()
	if err = c.wait(ctx, address, taskstate.Running); err != nil {
		return -1, err
	}
	transport := rpc.StageClient{HTTP: c.http, URL: address + "/stage", Headers: c.headers, Delta: true, MaxBytes: int64(t.Spec.Disk) << 30}
	return transport.Run(ctx, stage, streams.WorkspaceDir, streams.Stdout, streams.Stderr)
}
