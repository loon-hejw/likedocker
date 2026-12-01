package microvm

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"

	"github.com/hejw/likedocker/internal/core/netutil"
	"github.com/hejw/likedocker/internal/core/taskstate"
	"github.com/hejw/likedocker/internal/driver"
	"github.com/hejw/likedocker/internal/egress"
	"github.com/hejw/likedocker/internal/rpc"
)

const opBindWarm = "bind-warm-member"

type bindingRequest struct {
	spec  driver.Spec
	reply chan error
}

func (b *Backend) BindWarm(ctx context.Context, s driver.Spec) error {
	if err := driver.ApplyPolicy(&s); err != nil {
		return err
	}
	if err := driver.Validate(driver.MicroVM, b.Capabilities(), s); err != nil {
		return err
	}
	if err := egress.CheckCredentials(s.Policy, s.Tenant, s.Owner); err != nil {
		return err
	}
	store, t, err := b.Config.Find(s.ID)
	if err != nil {
		return err
	}
	defer store.Close()
	if !t.ClusterManaged || t.Spec == nil {
		return errors.New("warm disk is not cluster managed")
	}
	bound := reflect.DeepEqual(*t.Spec, s)
	if !bound && !reflect.DeepEqual(*t.Spec, s.WarmSource()) {
		return errors.New("warm disk assignment mismatch")
	}
	// A new TLS trust bundle is installed during VM preparation. Bind the disk
	// under its writer lease and restart only for claims requiring new credentials.
	if t.State == taskstate.Running {
		if bound {
			return nil
		}
		if s.Policy == nil || len(s.Policy.Secrets) == 0 {
			raw, err := json.Marshal(s)
			if err != nil {
				return err
			}
			_, err = rpc.Local(filepath.Join(netutil.RunDir, s.ID, "control.sock")).Call(ctx, rpc.Request{Op: opBindWarm, Data: raw})
			return err
		}
		if err = Stop(s.ID); err != nil {
			return err
		}
	}
	disk, lease, err := store.claim(s.ID)
	if err != nil {
		return err
	}
	if disk.Spec == nil || (!reflect.DeepEqual(*disk.Spec, s) && !reflect.DeepEqual(*disk.Spec, s.WarmSource())) {
		lease.Close()
		return errors.New("warm disk assignment changed")
	}
	disk.Spec, disk.Workspace = &s, s.Workspace
	err = save(store.task(s.ID), disk)
	err = errors.Join(err, lease.Close())
	if err != nil {
		return err
	}
	return b.Config.Start(s.ID)
}

func (s *supervisor) bindTools(next driver.Spec, tools **toolServer) error {
	if !s.task.ClusterManaged || s.task.Spec == nil || !reflect.DeepEqual(*s.task.Spec, next.WarmSource()) {
		return errors.New("warm disk assignment changed")
	}
	if err := (*tools).drain(toolDrainTimeout); err != nil {
		return err
	}
	(*tools).close()
	previous := s.task
	s.task.Spec, s.task.Workspace = &next, next.Workspace
	fresh, err := s.startTools()
	if err == nil {
		err = save(s.store.task(s.task.ID), s.task)
		if err == nil {
			*tools = fresh
			return nil
		}
		fresh.close()
	}
	s.task = previous
	restored, reopen := s.startTools()
	if reopen == nil {
		*tools = restored
	}
	return errors.Join(err, reopen)
}

func claimAdmin(stop rpc.Handler, bind chan<- bindingRequest, closing <-chan struct{}) rpc.Handler {
	return func(ctx context.Context, r rpc.Request) (rpc.Result, error) {
		if r.Op != opBindWarm {
			return stop(ctx, r)
		}
		var spec driver.Spec
		if err := json.Unmarshal(r.Data, &spec); err != nil {
			return rpc.Result{}, err
		}
		req := bindingRequest{spec: spec, reply: make(chan error, 1)}
		select {
		case bind <- req:
		case <-ctx.Done():
			return rpc.Result{}, ctx.Err()
		case <-closing:
			return rpc.Result{}, errors.New("VM stopping")
		}
		select {
		case err := <-req.reply:
			return rpc.Result{}, err
		case <-ctx.Done():
			return rpc.Result{}, ctx.Err()
		case <-closing:
			return rpc.Result{}, errors.New("VM stopping")
		}
	}
}
