package microvm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/hejw/likedocker/internal/core/netutil"
	"github.com/hejw/likedocker/internal/rpc"
	"github.com/hejw/likedocker/internal/snapshot"
)

// Close cancels HTTP connections before their handlers finish. Track admitted
// handlers so the supervisor can keep its writer lock until their disk I/O ends.
type toolServer struct {
	server *http.Server
	mu     sync.Mutex
	closed bool
	active sync.WaitGroup
}

func (t *toolServer) admit() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	t.active.Add(1)
	return true
}
func (t *toolServer) handler(next rpc.Handler) rpc.Handler {
	return func(ctx context.Context, r rpc.Request) (rpc.Result, error) {
		if !t.admit() {
			return rpc.Result{}, errors.New("task is stopping")
		}
		defer t.active.Done()
		return next(ctx, r)
	}
}
func (t *toolServer) httpHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !t.admit() {
			http.Error(w, "task is stopping", http.StatusServiceUnavailable)
			return
		}
		defer t.active.Done()
		next.ServeHTTP(w, r)
	})
}

func (t *toolServer) stopAccepting() {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
}

func (t *toolServer) close() {
	t.stopAccepting()
	_ = t.server.Close()
	t.active.Wait()
}

func (t *toolServer) drain(timeout time.Duration) error {
	t.stopAccepting()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return t.drainContext(ctx)
}

func (t *toolServer) drainContext(ctx context.Context) error {
	t.stopAccepting()
	if t.server != nil {
		if err := t.server.Shutdown(ctx); err != nil {
			return err
		}
	}
	done := make(chan struct{})
	go func() { t.active.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *supervisor) startTools(ctx context.Context) (*toolServer, error) {
	revisions, err := s.prepareWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	return s.listenTools(revisions)
}

func (s *supervisor) listenTools(revisions snapshot.Backend) (*toolServer, error) {
	hasCaches := s.task.Spec != nil && len(s.task.Spec.CacheMounts) != 0
	listener, err := netutil.PrivateListener(filepath.Join(s.local, "tools.sock"), s.uid)
	if err != nil {
		return nil, err
	}
	tools := &toolServer{}
	var stage http.Handler
	if s.task.Spec != nil && s.task.Spec.Mode == "job" {
		stage = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tools.mu.Lock()
			if tools.closed {
				tools.mu.Unlock()
				http.Error(w, "task is stopping", 409)
				return
			}
			tools.active.Add(1)
			tools.mu.Unlock()
			defer tools.active.Done()
			if hasCaches && (r.Method == http.MethodPut || r.Method == http.MethodPost) {
				if err := s.machine.lockMutation(r.Context()); err != nil {
					http.Error(w, err.Error(), http.StatusRequestTimeout)
					return
				}
				defer s.machine.unlockMutation()
			}
			r.Header.Set(rpc.StageLimitHeader, fmt.Sprint(int64(s.task.Disk)<<30))
			if r.Method == http.MethodPost && hasCaches {
				rpc.StageHandler{Run: s.runCacheStage}.ServeHTTP(w, r)
				return
			}
			s.machine.guest.Stage().Forward(w, r)
		})
	}
	base := s.toolHandler(revisions, hasCaches)
	taskDir := s.store.task(s.task.ID)
	observed := func(ctx context.Context, r rpc.Request) (rpc.Result, error) {
		switch r.Op {
		case rpc.OpLog, rpc.OpLogs:
			return rpc.ExecutionLogs(taskDir, r)
		case rpc.OpExec:
			return rpc.RecordExec(taskDir, func() (rpc.Result, error) { return base(ctx, r) })
		case rpc.OpTree:
			r.TreeDeny = nil
			if s.task.Spec != nil && s.task.Spec.Policy != nil {
				r.TreeDeny = s.task.Spec.Policy.DenyRead
			}
		}
		return base(ctx, r)
	}
	tools.server = rpc.Serve(listener, tools.handler(s.withBranchLease(observed)), nil, stage)
	return tools, nil
}

func (s *supervisor) prepareWorkspace(ctx context.Context) (snapshot.Backend, error) {
	if s.task.Workspace == nil {
		return nil, nil
	}
	profile := snapshot.Profile{Directory: s.store.path}
	if configured := s.config.Profiles[s.task.Storage].WorkspaceStorage; configured != nil {
		profile = *configured
	}
	backend, err := profile.Open(ctx)
	if err != nil {
		return nil, err
	}
	revisions, err := snapshot.ForWorkspace(backend, *s.task.Workspace)
	if err != nil {
		return nil, err
	}
	if err = revisions.CheckConditions(ctx); err != nil {
		return nil, err
	}
	guest := s.machine.guest
	state, err := guest.Call(ctx, rpc.Request{Op: rpc.OpWorkspacePrepare})
	if err != nil {
		return nil, fmt.Errorf("prepare workspace (requires a workspace-capable guest template): %w", err)
	}
	if state.Stdout == "new" {
		_, err = rpc.UpdateWorkspace(ctx, revisions, guest, rpc.Request{Op: rpc.WorkspaceSync})
	}
	return revisions, err
}

func (m *machine) lockMutation(ctx context.Context) error {
	select {
	case m.mutations <- struct{}{}:
		if err := ctx.Err(); err != nil {
			m.unlockMutation()
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *machine) unlockMutation() { <-m.mutations }

func (m *machine) installPackages(ctx context.Context, r rpc.Request) (rpc.Result, error) {
	if !m.install {
		return rpc.Result{}, errors.New("package installation is disabled")
	}
	if err := rpc.ValidatePackages(r.Args); err != nil {
		return rpc.Result{}, err
	}
	if err := m.lockMutation(ctx); err != nil {
		return rpc.Result{}, err
	}
	defer m.unlockMutation()
	return m.guest.Call(ctx, rpc.Request{Op: rpc.OpInstall, Args: r.Args})
}

func (s *supervisor) toolHandler(revisions snapshot.Backend, hasCaches bool) rpc.Handler {
	var calls sync.RWMutex
	enabled := s.task.Workspace != nil
	managed := s.task.ClusterManaged
	guest := s.machine.guest
	return func(ctx context.Context, r rpc.Request) (rpc.Result, error) {
		if r.Op == rpc.OpWorkspaceEnabled {
			return rpc.Result{Stdout: strconv.FormatBool(enabled)}, nil
		}
		if err := r.ValidateTool(); err != nil {
			return rpc.Result{}, err
		}
		if (managed || hasCaches) && !r.ReadOnly() {
			if err := s.machine.lockMutation(ctx); err != nil {
				return rpc.Result{}, err
			}
			defer s.machine.unlockMutation()
		}
		if r.IsWorkspace() {
			if !enabled {
				return rpc.Result{}, errors.New("create this task with --workspace")
			}
			calls.Lock()
			defer calls.Unlock()
			return rpc.UpdateWorkspace(ctx, revisions, guest, r)
		}
		if managed || enabled {
			calls.RLock()
			defer calls.RUnlock()
		}
		if r.Op == rpc.OpExec {
			if s.task.Spec != nil {
				r.Env = append(append([]string(nil), s.task.Spec.Env...), r.Env...)
				if r.WorkingDir == "" {
					r.WorkingDir = s.task.Spec.WorkingDir
				}
				if err := s.task.Spec.Policy.CheckEnv(r.Env); err != nil {
					return rpc.Result{}, err
				}
			}
			return s.withCaches(ctx, func(ctx context.Context) (rpc.Result, error) { return guest.Call(ctx, r) })
		}
		return guest.Call(ctx, r)
	}
}
