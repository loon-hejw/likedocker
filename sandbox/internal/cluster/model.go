package cluster

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/project"
	"github.com/hejw/likedocker/sandbox/internal/wire"
)

type Principal struct {
	Tenant      string   `json:"tenant"`
	Owner       string   `json:"owner"`
	Permissions []string `json:"permissions"`
}

func (p Principal) valid() bool {
	if p.Tenant == "" || p.Owner == "" {
		return false
	}
	_, err := (project.Ref{Tenant: p.Tenant, Owner: p.Owner, Name: "identity"}).Bind(0)
	return err == nil
}
func (p Principal) allows(action string) bool { return slices.Contains(p.Permissions, action) }

type Spec struct {
	Kind      string   `json:"kind"`
	Storage   string   `json:"storage"`
	Arch      string   `json:"arch,omitempty"`
	Workspace string   `json:"workspace_id,omitempty"`
	CPUs      int      `json:"cpus"`
	Memory    int      `json:"memory_mib"`
	Disk      int      `json:"disk_gib"`
	Args      []string `json:"args,omitempty"`
	Timeout   int      `json:"timeout_seconds,omitempty"`
}

func (s *Spec) normalize(p Principal) error {
	if s.Kind == "" {
		s.Kind = "session"
	}
	if s.CPUs == 0 {
		s.CPUs = 2
	}
	if s.Memory == 0 {
		s.Memory = 2048
	}
	if s.Disk == 0 {
		s.Disk = 8
	}
	if s.Storage == "" || len(s.Storage) > 128 || strings.ContainsRune(s.Storage, 0) {
		return errors.New("a storage profile is required")
	}
	if s.CPUs < 1 || s.CPUs > 32 || s.Memory < 256 || s.Memory > 131072 || s.Disk < 1 || s.Disk > 1024 {
		return errors.New("invalid VM resource request")
	}
	if s.Arch != "" && s.Arch != "amd64" && s.Arch != "arm64" {
		return errors.New("invalid architecture")
	}
	if s.Workspace != "" {
		if _, err := (project.Ref{Tenant: p.Tenant, Owner: p.Owner, Name: s.Workspace}).Bind(0); err != nil {
			return err
		}
	}
	switch s.Kind {
	case "job":
		for _, arg := range s.Args {
			if strings.ContainsRune(arg, 0) {
				return errors.New("command arguments cannot contain NUL")
			}
		}
		return (wire.Request{Op: "exec", Args: s.Args, Timeout: s.Timeout}).ValidateTool()
	case "session":
		if len(s.Args) > 0 || s.Timeout != 0 {
			return errors.New("only jobs accept a command and timeout")
		}
		s.Args = nil
	default:
		return errors.New("kind must be session or job")
	}
	return nil
}

type Task struct {
	ID           string       `json:"id"`
	Tenant       string       `json:"tenant"`
	Owner        string       `json:"owner"`
	Spec         Spec         `json:"spec"`
	State        string       `json:"state"`
	RecoveryFrom string       `json:"-"`
	Node         string       `json:"node_id,omitempty"`
	Arch         string       `json:"arch,omitempty"`
	Kernel       string       `json:"kernel_sha256,omitempty"`
	Template     string       `json:"template_version,omitempty"`
	Provisioned  bool         `json:"provisioned"`
	Deleting     bool         `json:"deleting,omitempty"`
	Failure      string       `json:"error,omitempty"`
	Result       *wire.Result `json:"result,omitempty"`
	Created      time.Time    `json:"created_at"`
	Queued       time.Time    `json:"queued_at"`
	Placed       *time.Time   `json:"placed_at,omitempty"`
	Ready        *time.Time   `json:"ready_at,omitempty"`
	FirstExec    *time.Time   `json:"first_exec_at,omitempty"`
	DiskMS       int64        `json:"disk_ms"`
	BootMS       int64        `json:"boot_ms"`
}

type Report struct {
	Runtime         string   `json:"runtime"`
	Arch            string   `json:"arch"`
	Kernel          string   `json:"kernel_sha256"`
	Template        string   `json:"template_version"`
	Profiles        []string `json:"profiles"`
	CPUs            int      `json:"allocatable_cpus"`
	Memory          int      `json:"allocatable_memory_mib"`
	StartSlots      int      `json:"start_slots"`
	AvailableMemory int      `json:"host_available_memory_mib"`
	Live            []string `json:"live"`
}

type command struct {
	Op   string       `json:"op"`
	Task Task         `json:"task"`
	Tool wire.Request `json:"tool,omitempty"`
}

type observation struct {
	State  string       `json:"state"`
	Error  string       `json:"error,omitempty"`
	Result *wire.Result `json:"result,omitempty"`
	DiskMS int64        `json:"disk_ms,omitempty"`
	BootMS int64        `json:"boot_ms,omitempty"`
}

func newID() (string, error) {
	var b [12]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

type apiError struct {
	code    int
	message string
	unknown bool
}

func (e *apiError) Error() string        { return e.message }
func problem(code int, msg string) error { return &apiError{code: code, message: msg} }
func unknownOutcome(msg string) error    { return &apiError{code: 502, message: msg, unknown: true} }
func conflict(state string) error {
	return problem(http.StatusConflict, fmt.Sprintf("operation unavailable in state %s", state))
}

// A gate lives only while a call or waiter holds a reference to its sandbox.
type gate struct {
	token chan struct{}
	users int
}
type gates struct {
	mu      sync.Mutex
	entries map[string]*gate
}

func (g *gates) enter(ctx context.Context, id string, wait bool) (func(), bool) {
	g.mu.Lock()
	if g.entries == nil {
		g.entries = make(map[string]*gate)
	}
	e := g.entries[id]
	if e == nil {
		e = &gate{token: make(chan struct{}, 1)}
		g.entries[id] = e
	}
	e.users++
	g.mu.Unlock()
	drop := func() {
		g.mu.Lock()
		e.users--
		if e.users == 0 {
			delete(g.entries, id)
		}
		g.mu.Unlock()
	}
	if wait {
		select {
		case e.token <- struct{}{}:
		case <-ctx.Done():
			drop()
			return nil, false
		}
	} else {
		select {
		case e.token <- struct{}{}:
		default:
			drop()
			return nil, false
		}
	}
	return func() { <-e.token; drop() }, true
}
