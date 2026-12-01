// Package keylock coordinates work on individual keys.
package keylock

import (
	"context"
	"sync"
)

type gate struct {
	changed                        chan struct{}
	users, readers, waitingWriters int
	writer                         bool
}

// Gates can be used at its zero value.
type Gates struct {
	mu      sync.Mutex
	entries map[string]*gate
}

// Enter acquires exclusive access to a key.
func (g *Gates) Enter(ctx context.Context, id string, wait bool) (func(), bool) {
	return g.enter(ctx, id, wait, false)
}

// Shared readers can overlap. A queued writer takes priority over new readers.
func (g *Gates) Shared(ctx context.Context, id string, wait bool) (func(), bool) {
	return g.enter(ctx, id, wait, true)
}

func (g *Gates) enter(ctx context.Context, id string, wait, shared bool) (func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.entries == nil {
		g.entries = make(map[string]*gate)
	}
	e := g.entries[id]
	if e == nil {
		e = &gate{changed: make(chan struct{})}
		g.entries[id] = e
	}
	e.users++
	if !shared {
		e.waitingWriters++
	}
	for ctx.Err() == nil {
		if !e.writer && ((shared && e.waitingWriters == 0) || (!shared && e.readers == 0)) {
			if shared {
				e.readers++
			} else {
				e.waitingWriters--
				e.writer = true
			}
			return func() {
				g.mu.Lock()
				defer g.mu.Unlock()
				if shared {
					e.readers--
				} else {
					e.writer = false
				}
				g.drop(id, e, true)
			}, true
		}
		if !wait {
			break
		}
		changed := e.changed
		g.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
		}
		g.mu.Lock()
	}
	if !shared {
		e.waitingWriters--
	}
	g.drop(id, e, !shared && wait)
	return nil, false
}

// Called under mu. Wake waiters when a holder releases or a waiting writer leaves.
func (g *Gates) drop(id string, e *gate, wake bool) {
	e.users--
	if e.users == 0 {
		delete(g.entries, id)
	} else if wake {
		close(e.changed)
		e.changed = make(chan struct{})
	}
}
