package cluster

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/hejw/likedocker/internal/core/keylock"
	"github.com/hejw/likedocker/internal/core/taskstate"
	"github.com/hejw/likedocker/internal/rpc"
)

type server struct {
	pools   *poolManager
	cfg     ServerConfig
	store   taskStore
	clients map[string]*http.Client
	locks   keylock.Gates
}

func RunServer(ctx context.Context, cfg ServerConfig, db *sql.DB) error {
	if cfg.Listen == "" || len(cfg.Workers) == 0 || len(cfg.Credentials)+len(cfg.IdentityProxies) == 0 {
		return errors.New("server requires a listen address, workers and an identity mapping")
	}
	if err := cfg.PolicyCeiling.Normalize(); err != nil {
		return err
	}
	for hash, p := range cfg.Credentials {
		b, err := hex.DecodeString(hash)
		if err != nil || len(b) != 32 || !p.valid() || len(p.Permissions) == 0 {
			return errors.New("invalid credential digest or principal")
		}
	}
	for _, proxy := range cfg.IdentityProxies {
		if proxy == "" || proxy == controllerName {
			return errors.New("use a distinct identity proxy certificate")
		}
		if _, ok := cfg.Workers[proxy]; ok {
			return errors.New("worker cannot attest user identities")
		}
	}
	l := &cfg.Limits
	if l.User == 0 {
		l.User = 4
	}
	if l.Tenant == 0 {
		l.Tenant = 16
	}
	if l.Queue == 0 {
		l.Queue = 128
	}
	if l.IdleSeconds == 0 {
		l.IdleSeconds = 1800
	}
	if l.User < 1 || l.Tenant < 1 || l.Queue < 1 || l.IdleSeconds < -1 {
		return errors.New("invalid admission limits")
	}
	t, err := cfg.TLS.config()
	if err != nil {
		return err
	}
	t.ClientAuth = tls.VerifyClientCertIfGiven
	s := &server{cfg: cfg, clients: map[string]*http.Client{}}
	storage := store{db: db, limits: *l}
	for id, addr := range cfg.Workers {
		if !endpoint(addr) || !validWorker(id) {
			return fmt.Errorf("invalid worker %q", id)
		}
		s.clients[id] = client(t, id)
		defer s.clients[id].CloseIdleConnections()
		storage.workers = append(storage.workers, id)
	}

	s.store = storage
	db.SetMaxOpenConns(24)
	conn, err := leader(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = db.ExecContext(ctx, schema); err != nil {
		return err
	}
	if err = s.configurePools(ctx, storage); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	finished := make(chan error, 1)
	go func() { err := s.loop(ctx, conn.PingContext); finished <- err; cancel() }()
	err = serve(ctx, cfg.Listen, t, s.routes())
	cancel()
	return errors.Join(err, <-finished)
}

const maxConcurrentReconciles = 8

func (s *server) loop(ctx context.Context, checkSession func(context.Context) error) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	slots := make(chan struct{}, maxConcurrentReconciles)
	last := ""
	var active sync.WaitGroup
	defer active.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for ctx.Err() == nil {
		if err := checkSession(ctx); err != nil {
			return fmt.Errorf("control service lost its database session: %w", err)
		}
		if s.pools != nil {
			if err := s.pools.maintain(ctx); err != nil {
				log.Printf("warm pool reconciliation: %v", err)
			}
		}
		for ctx.Err() == nil {
			ok, err := s.store.place(ctx)
			if err != nil {
				log.Printf("sandbox placement: %v", err)
				break
			}
			if !ok {
				break
			}
		}
		ids, err := s.store.due(ctx)
		if err != nil {
			log.Printf("sandbox reconciliation: %v", err)
		}
		start := slices.Index(ids, last) + 1
		for offset := range len(ids) {
			id := ids[(start+offset)%len(ids)]
			if len(slots) == cap(slots) {
				break
			}
			release, ok := s.locks.Enter(ctx, id, false)
			if !ok {
				continue
			}
			last = id
			slots <- struct{}{}
			active.Add(1)
			go func() {
				defer active.Done()
				defer func() { <-slots }()
				defer release()
				defer observeReconcile()()
				if err := s.reconcile(ctx, id); err != nil && ctx.Err() == nil {
					log.Printf("sandbox %s: %v", id, err)
				}
			}()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
	return nil
}

func (s *server) rpc(ctx context.Context, t Task, op string, req rpc.Request) (observation, error) {
	c := s.clients[t.Node]
	if c == nil {
		return observation{}, errors.New("worker is not registered")
	}
	ctx, stop := context.WithTimeout(ctx, (rpc.MaxTimeout+180)*time.Second)
	defer stop()
	var out observation
	err := post(ctx, c, s.cfg.Workers[t.Node]+"/internal/command", command{Op: op, Task: t, Tool: req}, &out)
	return out, err
}

func (s *server) reconcile(ctx context.Context, id string) error {
	t, err := s.store.task(ctx, id)
	if err != nil {
		return err
	}
	switch t.State {
	case forkState:
		return s.reconcileFork(ctx, t)
	case bindingState:
		return s.reconcileClaim(ctx, t)
	case taskstate.Starting:
		return s.reconcileStarting(ctx, t)
	case taskstate.Running:
		return s.reconcileRunning(ctx, t)
	case taskstate.Recovery:
		return s.reconcileRecovery(ctx, t)
	case taskstate.Executing:
		// The process holding the per-task gate handles normal completion. Seeing
		// this phase here means it stopped before persisting the result.
		return s.unknownJob(ctx, t)
	case taskstate.Stopping:
		o, err := s.rpc(ctx, t, opStop, rpc.Request{})
		if err != nil {
			return err
		}
		if o.State == taskstate.SyncPending {
			return fmt.Errorf("retry pending snapshot: %s", o.Error)
		}
		if o.State == taskstate.Stopped {
			return s.stopped(ctx, t, o.Error)
		}
		return s.store.transition(ctx, t, taskstate.Recovery, "stop needs verification: "+o.State+" "+o.Error)
	case taskstate.Removing:
		node, op, err := s.store.nextCleanup(ctx, t)
		if err != nil {
			return err
		}
		if op != "" {
			if node == "" {
				return nil
			} // Wait for a compatible holder to reconnect.
			assignment := t
			assignment.Node = node
			o, err := s.rpc(ctx, assignment, op, rpc.Request{})
			if err != nil {
				return err
			}
			if o.Error != "" || (op == opRemove && o.State != taskstate.Absent) {
				return fmt.Errorf("retire %s on %s: %s %s", t.ID, node, o.State, o.Error)
			}
			if t.Spec.backend() != "microvm" {
				return s.store.ackCleanup(ctx, t.ID, node, op)
			}
		}
		failed := !t.Provisioned && t.Failure != ""
		t.Provisioned = false
		if t.Deleting {
			return s.store.transition(ctx, t, taskstate.Deleted, "")
		}
		if failed {
			return s.store.transition(ctx, t, taskstate.Failed, t.Failure)
		}
		return s.store.transition(ctx, t, taskstate.Completed, t.Failure)
	}
	return nil
}

func (s *server) stopped(ctx context.Context, t Task, reason string) error {
	if t.Spec.Kind == "job" && t.Result == nil {
		if reason == "" {
			reason = "job stopped before a result was recorded"
		}
		t.Result = &rpc.Result{Error: reason}
	}
	if t.Deleting || t.Spec.Kind != "session" {
		return s.store.transition(ctx, t, taskstate.Removing, reason)
	}
	return s.store.transition(ctx, t, taskstate.Stopped, reason)
}

func (s *server) unknownJob(ctx context.Context, t Task) error {
	t.Result = &rpc.Result{OutcomeUnknown: true, Error: "command outcome unknown; execution was not replayed"}
	return s.store.transition(ctx, t, taskstate.Stopping, t.Result.Error)
}

func (s *server) executeJob(ctx context.Context, t Task) error {
	if err := s.store.transition(ctx, t, taskstate.Executing, ""); err != nil {
		return err
	}
	t.State = taskstate.Executing
	o, err := s.rpc(ctx, t, opCall, rpc.Request{Op: rpc.OpExec, Args: t.Spec.Args, Timeout: t.Spec.Timeout})
	if err != nil || o.Result == nil {
		// Both transport errors and a guest losing its reply can follow command execution.
		return s.unknownJob(ctx, t)
	}
	t.Result = o.Result
	if err = s.store.touch(ctx, t.ID, t.Result.ExitCode == 0 && !t.Result.TimedOut); err != nil {
		return err
	}
	return s.store.transition(ctx, t, taskstate.Stopping, "")
}

func (s *server) reconcileStarting(ctx context.Context, t Task) error {
	if t.Deleting {
		return s.store.transition(ctx, t, taskstate.Recovery, "delete requested during startup")
	}
	o, err := s.rpc(ctx, t, opStart, rpc.Request{})
	if err != nil {
		return err
	} // Retry only this assignment.
	t.DiskMS, t.BootMS = o.DiskMS, o.BootMS
	if o.State == taskstate.Running && o.Error == "" {
		t.Provisioned = true
		return s.store.transition(ctx, t, taskstate.Running, "")
	}
	switch o.State {
	case taskstate.Created:
		if o.Error != "" {
			return s.store.transition(ctx, t, taskstate.Removing, o.Error)
		}
		return nil // Resume an interrupted start on the assigned node.
	case taskstate.SyncPending:
		return s.store.transition(ctx, t, taskstate.Stopping, o.Error)
	case taskstate.Absent:
		if !t.Provisioned {
			if t.Spec.backend() != "microvm" {
				return s.store.transition(ctx, t, taskstate.Removing, o.Error)
			}
			return s.store.transition(ctx, t, taskstate.Failed, o.Error)
		}
	case taskstate.Stopped:
		t.Provisioned = true
		return s.stopped(ctx, t, o.Error)
	}
	return s.store.transition(ctx, t, taskstate.Recovery, o.Error)
}

func (s *server) reconcileRunning(ctx context.Context, t Task) error {
	if t.Deleting {
		return s.store.transition(ctx, t, taskstate.Stopping, "")
	}
	if t.Spec.Kind == "job" {
		return s.executeJob(ctx, t)
	}
	idle, err := s.store.idle(ctx, t.ID)
	if err != nil {
		return err
	}
	if idle {
		return s.store.transition(ctx, t, taskstate.Stopping, "")
	}

	o, err := s.rpc(ctx, t, opStatus, rpc.Request{})
	if err != nil {
		return err
	}
	switch o.State {
	case taskstate.Running:
		return nil
	case taskstate.Stopped:
		t.Provisioned = true
		return s.stopped(ctx, t, o.Error)
	default:
		return s.store.transition(ctx, t, taskstate.Recovery, "worker could not confirm a live sandbox: "+o.State+" "+o.Error)
	}
}

func (s *server) reconcileRecovery(ctx context.Context, t Task) error {
	o, err := s.rpc(ctx, t, opStatus, rpc.Request{})
	if err != nil {
		return err
	}
	switch o.State {
	case taskstate.Created:
		if t.Deleting || t.RecoveryFrom == taskstate.Removing || t.RecoveryFrom == taskstate.Stopping {
			return s.store.transition(ctx, t, taskstate.Removing, t.Failure)
		}
		return s.store.transition(ctx, t, taskstate.Starting, "")
	case taskstate.SyncPending:
		return s.store.transition(ctx, t, taskstate.Stopping, o.Error)
	case taskstate.Running:
		t.Provisioned = true
		if t.Deleting || t.Result != nil || t.RecoveryFrom == taskstate.Stopping || t.RecoveryFrom == taskstate.Removing {
			return s.store.transition(ctx, t, taskstate.Stopping, t.Failure)
		}
		return s.store.transition(ctx, t, taskstate.Running, "")
	case taskstate.Stopped:
		t.Provisioned = true
		return s.stopped(ctx, t, o.Error)
	case taskstate.Absent:
		if t.Deleting || t.RecoveryFrom == taskstate.Removing {
			return s.store.transition(ctx, t, taskstate.Removing, t.Failure)
		}
		if t.RecoveryFrom == taskstate.Starting {
			return s.store.transition(ctx, t, taskstate.Starting, t.Failure)
		}
	}
	return nil
}
