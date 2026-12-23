// Package clikit holds concurrency and state-machine primitives shared across
// CLI adapters (claudecli, agycli, picli): a close-safe event Emitter, an RPC
// Pending-request correlator, the Turns driver that gives a CLI without a
// message queue of its own Claude Code's, and shared slash/tool permission
// helpers.
package clikit

import "sync"

// Emitter is a buffered channel with thread-safe Send and idempotent Close.
// Send never panics on a closed channel and never blocks past Cancel/Close,
// even when the channel buffer is full and no consumer is draining it.
type Emitter[T any] struct {
	ch         chan T
	done       chan struct{}
	cancelOnce sync.Once

	mu     sync.RWMutex
	closed bool
}

// NewEmitter returns an Emitter with the given channel buffer size.
func NewEmitter[T any](buf int) *Emitter[T] {
	return &Emitter[T]{
		ch:   make(chan T, buf),
		done: make(chan struct{}),
	}
}

// Chan returns the receive-only channel of emitted items. It closes when Close
// is called.
func (e *Emitter[T]) Chan() <-chan T { return e.ch }

// Send delivers v to the channel unless Cancel or Close has been called.
// It returns true if v was sent and false if the emitter is closing or closed.
func (e *Emitter[T]) Send(v T) bool {
	e.mu.RLock()
	if e.closed {
		e.mu.RUnlock()
		return false
	}
	// Fast check: prefer aborting once Cancel/Close has begun.
	select {
	case <-e.done:
		e.mu.RUnlock()
		return false
	default:
	}
	select {
	case e.ch <- v:
		e.mu.RUnlock()
		return true
	case <-e.done:
		e.mu.RUnlock()
		return false
	}
}

// Cancel unblocks any Send waiting on a full buffer without closing the output
// channel yet. Callers that must acquire outer locks before Close can call
// Cancel first to avoid deadlocking against a Send holding those locks.
func (e *Emitter[T]) Cancel() {
	e.cancelOnce.Do(func() { close(e.done) })
}

// Close cancels any blocked Send, marks the emitter closed, and closes the
// underlying channel exactly once.
func (e *Emitter[T]) Close() {
	e.Cancel()
	e.mu.Lock()
	if !e.closed {
		e.closed = true
		close(e.ch)
	}
	e.mu.Unlock()
}

// IsClosed reports whether ch is closed without blocking.
func IsClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}
