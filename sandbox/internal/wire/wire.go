// Package wire is the bounded RPC shared by the host and the guest.
package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"
)

const (
	ProjectSave       = "workspace_save"
	ProjectSync       = "workspace_sync"
	RunDir            = "/run/likedocker-sandbox"
	Workspace         = "/workspace"
	AgentPort         = 7000
	ProxyPort         = 7001
	NativeProxySocket = "/run/likedocker-proxy.sock"
	MaxFile           = 8 << 20
	MaxOutput         = 64 << 10
	MaxMessage        = 12 << 20
	MaxTimeout        = 600
)

var idPattern = regexp.MustCompile("^[0-9a-f]{24}$")

func ValidID(id string) bool { return idPattern.MatchString(id) }
func ToolsSocket(id string) (string, error) {
	if !ValidID(id) {
		return "", errors.New("invalid task ID")
	}
	return filepath.Join(RunDir, id, "tools.sock"), nil
}

type Request struct {
	Op       string   `json:"op"`
	Args     []string `json:"args,omitempty"`
	Path     string   `json:"path,omitempty"`
	Data     []byte   `json:"data,omitempty"`
	Timeout  int      `json:"timeout_seconds,omitempty"`
	Revision string   `json:"revision,omitempty"`
	Resolve  []string `json:"resolve,omitempty"`
}
type WorkspaceResult struct {
	Status    string   `json:"status"`
	Base      string   `json:"base_revision"`
	Revision  string   `json:"revision"`
	Conflicts []string `json:"conflicts,omitempty"`
}

func (r *WorkspaceResult) Rejected() bool {
	return r.Status == "conflict" || r.Status == "stale_revision"
}
func (r Request) IsProject() bool { return r.Op == ProjectSave || r.Op == ProjectSync }

type Result struct {
	// AfterSend is local to the serving process. Guest shutdown needs to send
	// its completed sync acknowledgement before systemd closes the transport.
	AfterSend      func()           `json:"-"`
	ExitCode       int              `json:"exit_code"`
	Stdout         string           `json:"stdout,omitempty"`
	Stderr         string           `json:"stderr,omitempty"`
	TimedOut       bool             `json:"timed_out"`
	OutcomeUnknown bool             `json:"outcome_unknown,omitempty"`
	Truncated      bool             `json:"truncated"`
	Data           []byte           `json:"data,omitempty"`
	Error          string           `json:"error,omitempty"`
	Workspace      *WorkspaceResult `json:"workspace,omitempty"`
}

func (r Request) ValidateTool() error {
	switch r.Op {
	case ProjectSave, ProjectSync:
		if (r.Revision != "") != (len(r.Resolve) > 0) || (r.Revision != "" && !ValidID(r.Revision)) {
			return errors.New("conflict resolution requires paths and their observed revision")
		}
		for _, p := range r.Resolve {
			if p == "." || !fs.ValidPath(p) || slices.Contains([]byte(p), 0) {
				return errors.New("expected a workspace-relative conflict path")
			}
		}
	case "exec":
		if len(r.Args) == 0 || r.Args[0] == "" {
			return errors.New("exec requires an argument vector")
		}
		if r.Timeout < 0 || r.Timeout > MaxTimeout {
			return fmt.Errorf("timeout must be 0..%d seconds", MaxTimeout)
		}
	case "read", "write":
		if r.Path == "." || !filepath.IsLocal(r.Path) {
			return errors.New("expected a file path relative to /workspace")
		}
		if len(r.Data) > MaxFile {
			return errors.New("file exceeds 8 MiB")
		}
	default:
		return errors.New("unknown tool")
	}
	return nil
}

type Handler func(context.Context, Request) (Result, error)

func Serve(l net.Listener, handler Handler, projectFiles ...http.Handler) *http.Server {
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/project-files" && len(projectFiles) > 0 {
			_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
			projectFiles[0].ServeHTTP(w, r)
			return
		}
		if r.Method != "POST" || r.URL.Path != "/call" {
			http.NotFound(w, r)
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxMessage))
		decoder.DisallowUnknownFields()
		var req Request
		if err := decoder.Decode(&req); err != nil {
			http.Error(w, "invalid or oversized request", 400)
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			http.Error(w, "invalid request framing", 400)
			return
		}
		res, err := handler(r.Context(), req)
		if err != nil {
			res = Result{Error: err.Error()}
		}
		w.Header().Set("Content-Type", "application/json")
		data, err := json.Marshal(res)
		if err != nil {
			http.Error(w, "invalid result", 500)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		if _, err = w.Write(data); err == nil && res.AfterSend != nil {
			if http.NewResponseController(w).Flush() == nil {
				res.AfterSend()
			}
		}
	})
	go srv.Serve(l)
	return srv
}

type Dial func(context.Context) (net.Conn, error)
type Client struct{ http *http.Client }

func NewClient(dial Dial) *Client {
	t := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) }}
	return &Client{&http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func Local(path string) *Client {
	return NewClient(func(ctx context.Context) (net.Conn, error) { return (&net.Dialer{}).DialContext(ctx, "unix", path) })
}
func (c *Client) Call(ctx context.Context, r Request) (Result, error) {
	var out Result
	body, err := json.Marshal(r)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://sandbox/call", bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("sandbox protocol: %s", resp.Status)
	}
	raw, err := ReadLimited(resp.Body, MaxMessage)
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}
func ReadLimited(r io.Reader, max int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if int64(len(b)) > max {
		return nil, fmt.Errorf("data exceeds %d bytes", max)
	}
	return b, err
}

// Half-close each destination so protocols can finish sending their response.
func Relay(a, b net.Conn) {
	defer a.Close()
	defer b.Close()
	done := make(chan struct{}, 1)
	transfer := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}
	go func() { transfer(a, b); done <- struct{}{} }()
	transfer(b, a)
	<-done
}
func PrivateListener(path string, uid int) (net.Listener, error) {
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err = os.Chmod(path, 0600); err == nil && uid >= 0 {
		err = os.Chown(path, uid, -1)
	}
	if err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}
