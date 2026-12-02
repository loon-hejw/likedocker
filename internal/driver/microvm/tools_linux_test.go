package microvm

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hejw/likedocker/internal/cachemount"

	"github.com/hejw/likedocker/internal/driver"
	"github.com/hejw/likedocker/internal/rpc"
	"github.com/hejw/likedocker/internal/workspace"
)

func TestLocalCachedExecSerializesWrites(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	digest := make(chan struct{})
	calls := make(chan string, 2)
	guest := rpc.Serve(l, func(ctx context.Context, r rpc.Request) (rpc.Result, error) {
		if r.Op == rpc.OpCacheDigest {
			close(digest)
			<-ctx.Done()
			return rpc.Result{}, ctx.Err()
		}
		calls <- r.Op
		return rpc.Result{}, nil
	}, nil)
	defer guest.Close()
	s := supervisor{task: Task{Spec: &driver.Spec{CacheProject: "project", CacheMounts: []cachemount.Mount{{Tool: "pip", Mode: "locked", Lockfile: "lock"}}}}}
	s.machine = &machine{install: true, mutations: make(chan struct{}, 1), guest: rpc.NewClient(func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", l.Addr().String())
	})}
	handle := s.toolHandler(nil, true)
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	execDone := make(chan error, 1)
	go func() { _, err := handle(run, rpc.Request{Op: rpc.OpExec, Args: []string{"true"}}); execDone <- err }()
	select {
	case <-digest:
	case <-ctx.Done():
		t.Fatal("cached execution did not reach the guest")
	}
	installDone := make(chan error, 1)
	go func() {
		_, err := s.machine.installPackages(ctx, rpc.Request{Op: rpc.OpInstall, Args: []string{"make"}})
		installDone <- err
	}()
	writeDone := make(chan error, 1)
	go func() { _, err := handle(ctx, rpc.Request{Op: rpc.OpWrite, Path: "lock"}); writeDone <- err }()
	select {
	case op := <-calls:
		t.Fatalf("%s crossed a running cached execution", op)
	case <-time.After(35 * time.Millisecond):
	}
	cancel()
	if err := <-execDone; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}
	if err := <-installDone; err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatal("queued write or install did not reach the guest")
	}
}

func TestGuestCacheCleanupRetriesOnlyFailedMounts(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	arrived := make(chan string, 3)
	resume := make(chan struct{})
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- filepath.Base(r.URL.Path)
		<-resume
		if strings.HasSuffix(r.URL.Path, "/npm") {
			http.Error(w, "still draining", http.StatusConflict)
		}
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	defer srv.Close()
	m := &machine{guest: rpc.NewClient(func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", l.Addr().String())
	})}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	mounts := []rpc.GuestCache{{Lease: "123456789abcdef012345678", Tool: "pip"}, {Lease: "123456789abcdef012345678", Tool: "npm"}}
	done := make(chan error, 1)
	go func() { done <- m.deleteGuestCaches(ctx, mounts) }()
	for range mounts {
		select {
		case <-arrived:
		case <-ctx.Done():
			close(resume)
			t.Fatal("one DELETE blocked its sibling")
		}
	}
	close(resume)
	if err := <-done; err == nil || len(m.pendingDeletes) != 1 || m.pendingDeletes[0] != mounts[1] {
		t.Fatalf("cleanup: %v, pending %+v", err, m.pendingDeletes)
	}
	s := supervisor{machine: m, task: Task{Spec: &driver.Spec{CacheMounts: []cachemount.Mount{{Tool: "pip"}}}}}
	_, err = s.withCaches(ctx, func(context.Context) (rpc.Result, error) {
		t.Fatal("execution crossed outstanding cleanup")
		return rpc.Result{}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "previous guest cache checkout") || <-arrived != "npm" {
		t.Fatal(err)
	}
}

func TestStopRequestsShareRetirementResult(t *testing.T) {
	stops := make(chan chan error)
	closing := make(chan struct{})
	stop := stopHandler(stops, closing)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 2)
	for range 2 {
		go func() { _, err := stop(ctx, rpc.Request{Op: rpc.OpStop}); done <- err }()
	}
	var reply chan error
	select {
	case reply = <-stops:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	close(closing)
	outcome := errors.New("retirement failed")
	reply <- outcome
	for range 2 {
		if err := <-done; !errors.Is(err, outcome) {
			t.Fatalf("concurrent Stop: %v", err)
		}
	}
}

func TestToolDrainCancelsOnlyAfterDeadline(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tools := new(toolServer)
	entered, exited := make(chan struct{}), make(chan struct{})
	tools.server = rpc.Serve(l, tools.handler(func(ctx context.Context, r rpc.Request) (rpc.Result, error) {
		close(entered)
		defer close(exited)
		<-ctx.Done()
		return rpc.Result{}, ctx.Err()
	}), nil)
	defer tools.close()
	client := rpc.NewClient(func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", l.Addr().String())
	})
	complete := make(chan struct{})
	go func() { defer close(complete); client.Call(t.Context(), rpc.Request{Op: rpc.OpHealth}) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("tool did not start")
	}
	if err := tools.drain(20 * time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain: %v", err)
	}
	tools.close()
	select {
	case <-exited:
	default:
		t.Fatal("tool still running after close")
	}
	<-complete
}

func TestWarmBindingListenerFailureRetiresPreparedWorkspace(t *testing.T) {
	const id = "123456789abcdef012345678"
	store := &Store{path: t.TempDir()}
	var err error
	store.dir, err = os.Open(store.path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dir := store.task(id)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	lease, err := os.Create(filepath.Join(dir, "writer.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	target := driver.Spec{ID: id, Tenant: "tenant-a", Owner: "owner", Workspace: &workspace.Ref{Tenant: "tenant-a", Owner: "owner", Name: "project"}}
	source := target.WarmSource()
	s := supervisor{store: store, local: t.TempDir(), task: Task{ID: id, Spec: &source, State: "running", ClusterManaged: true}}
	if err = save(dir, s.task); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	prepared := make(chan struct{}, 1)
	guest := rpc.Serve(listener, func(_ context.Context, r rpc.Request) (rpc.Result, error) {
		task, err := store.load(id)
		if err != nil {
			return rpc.Result{}, err
		}
		if r.Op != rpc.OpWorkspacePrepare || !task.Binding || task.Spec == nil || task.Spec.Tenant != target.Tenant {
			return rpc.Result{}, errors.New("workspace reached before durable reservation")
		}
		prepared <- struct{}{}
		return rpc.Result{Stdout: "ready"}, nil
	}, nil)
	defer guest.Close()
	s.machine = &machine{guest: rpc.NewClient(func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", listener.Addr().String())
	})}
	if err := os.Mkdir(filepath.Join(s.local, "tools.sock"), 0700); err != nil {
		t.Fatal(err)
	}
	old := &toolServer{server: &http.Server{}}
	fresh, err := s.bindTools(bindingRequest{ctx: t.Context(), spec: target}, old, nil)
	if err == nil || fresh != nil || !old.closed {
		t.Fatalf("listener failure left claim available: %v", err)
	}
	select {
	case <-prepared:
	default:
		t.Fatal("guest workspace was never prepared")
	}
	branch, err := branchLock(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.retire(t.Context(), id, lease, branch); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, filepath.Join(store.path, ".removed-"+id)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("retired task still present: %v", err)
		}
	}
}

func TestInterruptedWarmImportClosesPreparation(t *testing.T) {
	for _, cause := range []string{"stop", "exit", "cancel"} {
		t.Run(cause, func(t *testing.T) {
			const key = "123456789abcdef012345678"
			st := &Store{path: t.TempDir()}
			if err := os.Mkdir(st.task(key), 0700); err != nil {
				t.Fatal(err)
			}
			target := driver.Spec{ID: key, Tenant: "tenant", Owner: "owner", Workspace: &workspace.Ref{Tenant: "tenant", Owner: "owner", Name: "project"}}
			source := target.WarmSource()
			entered, left := make(chan struct{}), make(chan struct{})
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			srv := rpc.Serve(l, func(ctx context.Context, r rpc.Request) (rpc.Result, error) {
				close(entered)
				<-ctx.Done()
				close(left)
				return rpc.Result{}, ctx.Err()
			}, nil)
			defer srv.Close()
			exited := make(chan struct{})
			m := &machine{done: exited, guest: rpc.NewClient(func(ctx context.Context) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", l.Addr().String())
			})}
			s := &supervisor{store: st, task: Task{ID: key, Spec: &source, ClusterManaged: true}, machine: m}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			done := make(chan error, 1)
			stops := make(chan chan error, 1)
			reply := make(chan error, 1)
			go func() {
				_, e := s.bindTools(bindingRequest{ctx: ctx, spec: target}, &toolServer{server: &http.Server{}}, stops)
				done <- e
			}()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("import never started")
			}
			switch cause {
			case "stop":
				stops <- reply
			case "exit":
				close(exited)
			case "cancel":
				cancel()
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("interrupted import succeeded")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("import did not stop")
			}
			select {
			case <-left:
			case <-time.After(2 * time.Second):
				t.Fatal("guest import still active")
			}
			if (s.reply == reply) != (cause == "stop") {
				t.Fatal("stop response ownership")
			}
			disk, err := st.load(key)
			if err != nil || !disk.Binding || disk.Spec.Tenant != target.Tenant {
				t.Fatal("interrupted assignment was reusable", err)
			}
		})
	}
}
