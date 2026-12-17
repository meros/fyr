package clikit

import (
	"sync"
	"sync/atomic"
)

type pendingEntry[R any] struct {
	ch   chan R
	meta any
}

// Pending correlates outbound RPC requests with inbound responses by string ID.
// It is zero-value usable and safe for concurrent use; Close closes every
// in-flight waiter channel and rejects subsequent Register calls immediately
// so no waiter can hang after process exit.
type Pending[R any] struct {
	seq atomic.Int64

	mu     sync.Mutex
	closed bool
	items  map[string]pendingEntry[R]
}

// Next returns the next monotonically increasing request number.
func (p *Pending[R]) Next() int64 { return p.seq.Add(1) }

// SetCounter advances the request counter (used on reattach to avoid colliding
// with pre-restart request IDs).
func (p *Pending[R]) SetCounter(n int64) { p.seq.Store(n) }

// Register allocates a buffered response channel for id. The returned drop
// function removes id when the caller times out or fails to write. If Close
// has already been called, Register returns an already-closed channel, a no-op
// drop, and ok=false.
func (p *Pending[R]) Register(id string) (ch <-chan R, drop func(), ok bool) {
	return p.RegisterWith(id, nil)
}

// RegisterWith is Register with optional per-request metadata returned by Take.
func (p *Pending[R]) RegisterWith(id string, meta any) (ch <-chan R, drop func(), ok bool) {
	c := make(chan R, 1)
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		close(c)
		return c, func() {}, false
	}
	if p.items == nil {
		p.items = map[string]pendingEntry[R]{}
	}
	p.items[id] = pendingEntry[R]{ch: c, meta: meta}
	p.mu.Unlock()
	drop = func() {
		p.mu.Lock()
		delete(p.items, id)
		p.mu.Unlock()
	}
	return c, drop, true
}

// Resolve removes id and delivers resp to its waiter, returning true if a
// waiter was registered.
func (p *Pending[R]) Resolve(id string, resp R) bool {
	ch, _, ok := p.Take(id)
	if !ok {
		return false
	}
	ch <- resp
	return true
}

// Take removes id and returns its send-only response channel and metadata so
// the caller can inspect metadata before delivering a response. Because id is
// removed under the lock, Close will not close the returned channel.
func (p *Pending[R]) Take(id string) (ch chan<- R, meta any, ok bool) {
	p.mu.Lock()
	e, found := p.items[id]
	if found {
		delete(p.items, id)
	}
	p.mu.Unlock()
	if !found {
		return nil, nil, false
	}
	return e.ch, e.meta, true
}

// Close closes every currently pending waiter channel and prevents any future
// registrations from blocking.
func (p *Pending[R]) Close() {
	p.mu.Lock()
	p.closed = true
	for id, e := range p.items {
		close(e.ch)
		delete(p.items, id)
	}
	p.mu.Unlock()
}

// Len returns the number of currently registered pending requests.
func (p *Pending[R]) Len() int {
	p.mu.Lock()
	n := len(p.items)
	p.mu.Unlock()
	return n
}
