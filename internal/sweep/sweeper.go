package sweep

import (
	"context"
	"sync/atomic"
	"time"
)

// Sweeper runs the leftover tracker and the temp sweep on a clock
// (V0.176, V0.worktree-sweep, V0.sweep-package): nothing before Start, so the
// runner's CLIs are adopted after a restart and an adopted CLI is never taken
// for a leftover; then the leftovers and the temp files at once and every
// Every, and the worktrees on the first tick and every WorktreesEvery-th
// after, off the loop (git for every worktree).
type Sweeper struct {
	Start          time.Duration
	Every          time.Duration
	WorktreesEvery int // 0 is 1

	Leftovers func() // the leftover tracker's tick; nil is none
	Files     func() // the temp sweep without worktrees; nil is none
	Worktrees func() // the worktree sweep; nil is none

	// The clock and the goroutine the worktree sweep runs in; nil is the
	// real time and a new goroutine. Tests drive them by hand.
	After  func(time.Duration) <-chan time.Time
	Ticker func(time.Duration) (c <-chan time.Time, stop func())
	Go     func(func())

	started atomic.Bool
}

// Started reports whether the start delay is over.
func (s *Sweeper) Started() bool { return s.started.Load() }

// Now sweeps the leftovers and the temp files at once (a run's end, a
// settle), once the start delay is over; before it, nothing.
func (s *Sweeper) Now() {
	if s.started.Load() {
		s.once()
	}
}

func (s *Sweeper) once() {
	if s.Leftovers != nil {
		s.Leftovers()
	}
	if s.Files != nil {
		s.Files()
	}
}

// Run waits out Start, then sweeps until ctx ends.
func (s *Sweeper) Run(ctx context.Context) {
	after, ticker, spawn := s.After, s.Ticker, s.Go
	if after == nil {
		after = time.After
	}
	if ticker == nil {
		ticker = func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTicker(d)
			return t.C, t.Stop
		}
	}
	if spawn == nil {
		spawn = func(f func()) { go f() }
	}
	every := s.WorktreesEvery
	if every <= 0 {
		every = 1
	}
	select {
	case <-ctx.Done():
		return
	case <-after(s.Start):
	}
	s.started.Store(true)
	c, stop := ticker(s.Every)
	defer stop()
	for n := 0; ; n++ {
		s.once()
		if n%every == 0 && s.Worktrees != nil {
			spawn(s.Worktrees)
		}
		select {
		case <-ctx.Done():
			return
		case <-c:
		}
	}
}
