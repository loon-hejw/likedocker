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
	"os"
	"strings"
	"sync"
	"time"

	"github.com/hejw/likedocker/sandbox/internal/wire"
)

type server struct {
	cfg     ServerConfig
	store   store
	clients map[string]*http.Client
	locks   gates
}

func RunServer(ctx context.Context, cfg ServerConfig) error {
	if cfg.Listen == "" || len(cfg.Workers) == 0 || len(cfg.Credentials)+len(cfg.IdentityProxies) == 0 {
		return errors.New("server requires a listen address, workers and an identity mapping")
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
	for id, addr := range cfg.Workers {
		if !endpoint(addr) || id == "" || strings.ContainsAny(id, "/*:") || id == controllerName {
			return fmt.Errorf("invalid worker %q", id)
		}
		s.clients[id] = client(t, id)
		defer s.clients[id].CloseIdleConnections()
		s.store.workers = append(s.store.workers, id)
	}
	db, err := sql.Open("postgres", os.Getenv("LIKEDOCKER_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(24)
	s.store.db = db
	s.store.limits = *l
	conn, err := leader(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = db.ExecContext(ctx, schema); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	finished := make(chan error, 1)
	go func() { err := s.loop(ctx, conn); finished <- err; cancel() }()
	err = serve(ctx, cfg.Listen, t, s.routes())
	cancel()
	return errors.Join(err, <-finished)
}
func (s *server) loop(ctx context.Context, leader *sql.Conn) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var active sync.WaitGroup
	defer active.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for ctx.Err() == nil {
		if err := leader.PingContext(ctx); err != nil {
			return fmt.Errorf("control service lost its database session: %w", err)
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
		for _, id := range ids {
			release, ok := s.locks.enter(ctx, id, false)
			if !ok {
				continue
			}
			active.Add(1)
			go func() {
				defer active.Done()
				defer release()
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
func (s *server) rpc(ctx context.Context, t Task, op string, req wire.Request) (observation, error) {
	c := s.clients[t.Node]
	if c == nil {
		return observation{}, errors.New("worker is not registered")
	}
	ctx, stop := context.WithTimeout(ctx, (wire.MaxTimeout+180)*time.Second)
	defer stop()
	var out observation
	err := post(ctx, c, s.cfg.Workers[t.Node]+"/internal/command", command{Op: op, Task: t, Tool: req}, &out)
	return out, err
}
func (s *server) reconcile(ctx context.Context, id string) error {
	t, err := scanTask(s.store.db.QueryRowContext(ctx, "SELECT "+columns+" FROM lksb_tasks WHERE id=$1", id))
	if err != nil {
		return err
	}
	switch t.State {
	case "starting":
		o, err := s.rpc(ctx, t, "start", wire.Request{})
		if err != nil {
			return err
		} // Retry only this assignment.
		t.DiskMS, t.BootMS = o.DiskMS, o.BootMS
		if o.State == "running" && o.Error == "" {
			t.Provisioned = true
			return s.store.transition(ctx, t, "running", "")
		}
		switch o.State {
		case "absent":
			if !t.Provisioned {
				if t.Deleting {
					return s.store.transition(ctx, t, "deleted", o.Error)
				}
				return s.store.transition(ctx, t, "failed", o.Error)
			}
		case "stopped":
			t.Provisioned = true
			return s.stopped(ctx, t, o.Error)
		}
		return s.store.transition(ctx, t, "recovery", o.Error)
	case "running":
		if t.Deleting {
			return s.store.transition(ctx, t, "stopping", "")
		}
		if t.Spec.Kind == "job" {
			return s.executeJob(ctx, t)
		}
		idle, err := s.store.idle(ctx, id)
		if err != nil {
			return err
		}
		if idle {
			return s.store.transition(ctx, t, "stopping", "")
		}
		fallthrough
	case "recovery":
		o, err := s.rpc(ctx, t, "status", wire.Request{})
		if err != nil {
			return err
		}
		switch o.State {
		case "running":
			if t.State == "recovery" {
				t.Provisioned = true
				if t.Deleting || t.Result != nil || t.RecoveryFrom == "stopping" || t.RecoveryFrom == "removing" {
					return s.store.transition(ctx, t, "stopping", t.Failure)
				}
				return s.store.transition(ctx, t, "running", "")
			}
			return nil
		case "stopped":
			t.Provisioned = true
			return s.stopped(ctx, t, o.Error)
		default:
			if t.State == "recovery" {
				if o.State == "absent" && t.RecoveryFrom == "removing" {
					return s.store.transition(ctx, t, "removing", t.Failure)
				}
				return nil
			}
			return s.store.transition(ctx, t, "recovery", "worker could not confirm a live sandbox: "+o.State+" "+o.Error)
		}
	case "executing":
		// The process holding the per-task gate handles normal completion. Seeing
		// this phase here means it stopped before persisting the result.
		return s.unknownJob(ctx, t)
	case "stopping":
		o, err := s.rpc(ctx, t, "stop", wire.Request{})
		if err != nil {
			return err
		}
		if o.State == "stopped" {
			return s.stopped(ctx, t, o.Error)
		}
		return s.store.transition(ctx, t, "recovery", "stop needs verification: "+o.State+" "+o.Error)
	case "removing":
		node, err := s.store.cleanupNode(ctx, t)
		if err != nil || node == "" {
			return err
		}
		t.Node = node
		o, err := s.rpc(ctx, t, "remove", wire.Request{})
		if err != nil {
			return err
		}
		if o.State == "absent" && o.Error == "" {
			t.Provisioned = false
			if t.Deleting {
				return s.store.transition(ctx, t, "deleted", "")
			}
			return s.store.transition(ctx, t, "completed", "")
		}
		if o.State == "stopped" {
			return fmt.Errorf("remove disk: %s", o.Error)
		}
		return s.store.transition(ctx, t, "recovery", "disk cleanup needs verification: "+o.State+" "+o.Error)
	}
	return nil
}
func (s *server) stopped(ctx context.Context, t Task, reason string) error {
	if t.Spec.Kind == "job" && t.Result == nil {
		if reason == "" {
			reason = "job stopped before a result was recorded"
		}
		t.Result = &wire.Result{Error: reason}
	}
	if t.Deleting || t.Spec.Kind == "job" {
		return s.store.transition(ctx, t, "removing", reason)
	}
	return s.store.transition(ctx, t, "stopped", reason)
}
func (s *server) unknownJob(ctx context.Context, t Task) error {
	t.Result = &wire.Result{OutcomeUnknown: true, Error: "command outcome unknown; execution was not replayed"}
	return s.store.transition(ctx, t, "stopping", t.Result.Error)
}
func (s *server) executeJob(ctx context.Context, t Task) error {
	if err := s.store.transition(ctx, t, "executing", ""); err != nil {
		return err
	}
	t.State = "executing"
	o, err := s.rpc(ctx, t, "call", wire.Request{Op: "exec", Args: t.Spec.Args, Timeout: t.Spec.Timeout})
	if err != nil || o.Result == nil {
		// Both transport errors and a guest losing its reply can follow command execution.
		return s.unknownJob(ctx, t)
	}
	t.Result = o.Result
	if err = s.store.touch(ctx, t.ID, t.Result.ExitCode == 0 && !t.Result.TimedOut); err != nil {
		return err
	}
	return s.store.transition(ctx, t, "stopping", "")
}
