// Package keylock serializes work on individual keys.
package keylock

import (
	"context"
	"sync"
)

// A gate lives only while a call or waiter holds a reference to its sandbox.
type gate struct {
	token chan struct{}
	users int
}

// Gates can be used at its zero value.
type Gates struct {
	mu      sync.Mutex
	entries map[string]*gate
}

// Enter acquires a key or returns false when the context ends or a nonblocking attempt fails.
func (g *Gates) Enter(ctx context.Context, id string, wait bool) (func(), bool) {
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
