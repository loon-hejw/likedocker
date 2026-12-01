package microvm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/hejw/likedocker/internal/cachemount"
	"github.com/hejw/likedocker/internal/core/filetree"
	"github.com/hejw/likedocker/internal/core/id"
	"github.com/hejw/likedocker/internal/rpc"
)

// A node owns the generations. The guest sees only a per-execution checkout.
func (s *supervisor) withCaches(ctx context.Context, run func(context.Context) (rpc.Result, error)) (result rpc.Result, err error) {
	spec := s.task.Spec
	if spec == nil || len(spec.CacheMounts) == 0 {
		return run(ctx)
	}
	// The guest has one disk sized for one complete set of checkouts.
	select {
	case s.cacheSlot <- struct{}{}:
		defer func() { <-s.cacheSlot }()
	case <-ctx.Done():
		return result, ctx.Err()
	}
	guest := s.machine.guest
	digest := func(path string) (string, error) {
		r, err := guest.Call(ctx, rpc.Request{Op: rpc.OpCacheDigest, Path: path})
		if err != nil {
			return "", err
		}
		return string(r.Data), nil
	}
	scope := spec.CacheScope(s.task.TemplateVersion + "/" + s.task.ImageKey)
	if !s.task.ClusterManaged && scope.Owner == "" {
		scope.Tenant = "local"
		scope.Owner = fmt.Sprintf("uid-%d", s.uid)
	}
	cache, err := cachemount.AcquireMounted(ctx, s.config.CacheRoot, scope, spec.CacheMounts, digest)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, cache.Close()) }()
	key, err := id.New()
	if err != nil {
		return result, err
	}
	limit := min(int64(s.task.Disk)<<30, cache.EntryBytes)
	var mounts []rpc.GuestCache
	defer func() {
		clean, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, m := range mounts {
			res, e := guest.CacheTransfer(clean, http.MethodDelete, m, limit, nil)
			if e == nil {
				e = res.Close()
			}
			err = errors.Join(err, e)
		}
	}()
	for _, e := range cache.Entries {
		m := rpc.GuestCache{Lease: key, Tool: e.Tool, ReadOnly: e.Mode == "readonly"}
		mounts = append(mounts, m)
		if err = uploadCache(ctx, guest, m, e.Dir, limit); err != nil {
			return result, err
		}
	}
	result, err = run(rpc.WithGuestCaches(ctx, mounts))
	if err != nil || result.ExitCode != 0 || result.TimedOut {
		return result, err
	}
	if err = cache.CheckLockfiles(); err != nil {
		return result, err
	}
	for i, e := range cache.Entries {
		if e.Mode != "locked" {
			continue
		}
		if err = downloadCache(ctx, guest, mounts[i], e.Dir, limit); err != nil {
			return result, err
		}
	}
	return result, cache.Publish()
}

func uploadCache(ctx context.Context, c *rpc.Client, m rpc.GuestCache, dir string, limit int64) error {
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := filetree.PackLimited(w, dir, cachemount.Format, nil, limit)
		w.CloseWithError(err)
		done <- err
	}()
	res, err := c.CacheTransfer(ctx, http.MethodPut, m, limit, r)
	r.CloseWithError(err)
	if res != nil {
		err = errors.Join(err, res.Close())
	}
	return errors.Join(err, <-done)
}

func downloadCache(ctx context.Context, c *rpc.Client, m rpc.GuestCache, dir string, limit int64) error {
	res, err := c.CacheTransfer(ctx, http.MethodGet, m, limit, nil)
	if err != nil {
		return err
	}
	defer res.Close()
	// The checkout is private to this command. The immutable head is only
	// replaced by Publish after all returned files and the lockfile validate.
	if err := filetree.RemoveTree(dir); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	return filetree.UnpackLimited(res, dir, cachemount.Format, limit)
}

func (s *supervisor) runCacheStage(ctx context.Context, c rpc.StageCommand, out, stderr io.Writer) (int, error) {
	r, err := s.withCaches(ctx, func(ctx context.Context) (rpc.Result, error) {
		code, e := s.machine.guest.Stage().Run(ctx, c, "", out, stderr)
		return rpc.Result{ExitCode: code}, e
	})
	return r.ExitCode, err
}
