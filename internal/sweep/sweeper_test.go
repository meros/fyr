package sweep

import (
	"context"
	"slices"
	"testing"
	"time"
)

// fakeSweeper is a Sweeper on a hand-driven clock: every call lands in ev in
// order, so the test reads what one tick did without waiting on wall time.
func fakeSweeper() (s *Sweeper, after, tick chan time.Time, ev chan string, durs *[]time.Duration, stopped chan bool) {
	after, tick, ev, stopped = make(chan time.Time), make(chan time.Time), make(chan string, 64), make(chan bool, 1)
	durs = &[]time.Duration{}
	s = &Sweeper{Start: 2 * time.Minute, Every: time.Minute, WorktreesEvery: 10,
		Leftovers: func() { ev <- "leftovers" },
		Files:     func() { ev <- "files" },
		Worktrees: func() { ev <- "worktrees" },
		After:     func(d time.Duration) <-chan time.Time { *durs = append(*durs, d); return after },
		Ticker: func(d time.Duration) (<-chan time.Time, func()) {
			*durs = append(*durs, d)
			return tick, func() { stopped <- true }
		},
		Go: func(f func()) { f() },
	}
	return
}

func drain(ev chan string) []string {
	var out []string
	for {
		select {
		case e := <-ev:
			out = append(out, e)
		default:
			return out
		}
	}
}

// V0.sweep-package: nothing runs before the start delay, not even a sweep
// asked for at a run's end; then the leftovers and files every tick, and the
// worktrees on the first tick and every tenth after.
func TestSweeperWaitsThenSweepsWorktreesEveryTenthTick(t *testing.T) {
	t.Parallel()
	s, after, tick, ev, durs, stopped := fakeSweeper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()

	s.Now()
	if s.Started() || len(drain(ev)) != 0 {
		t.Fatal("a sweep ran before the start delay")
	}
	after <- time.Time{}
	want := []string{"leftovers", "files", "worktrees"}
	for _, w := range want {
		if e := <-ev; e != w {
			t.Fatalf("first tick: %s, want %s", e, w)
		}
	}
	if !s.Started() {
		t.Fatal("not started after the delay")
	}
	worktrees := []int{0}
	for n := 1; n <= 20; n++ {
		tick <- time.Time{}
		if e1, e2 := <-ev, <-ev; e1 != "leftovers" || e2 != "files" {
			t.Fatalf("tick %d: %s %s", n, e1, e2)
		}
		if n%10 == 0 {
			if e := <-ev; e != "worktrees" {
				t.Fatalf("tick %d: %s, want worktrees", n, e)
			}
			worktrees = append(worktrees, n)
		}
	}
	tick <- time.Time{} // the 21st tick's sweep has run once this send returns and the loop waits again
	<-ev
	<-ev
	cancel()
	<-done
	if rest := drain(ev); len(rest) != 0 {
		t.Fatalf("extra sweeps: %v", rest)
	}
	if !slices.Equal(worktrees, []int{0, 10, 20}) {
		t.Fatalf("worktrees on ticks %v", worktrees)
	}
	if !slices.Equal(*durs, []time.Duration{2 * time.Minute, time.Minute}) {
		t.Fatalf("clock asked for %v", *durs)
	}
	select {
	case <-stopped:
	default:
		t.Fatal("the ticker was not stopped")
	}
	s.Now()
	if e1, e2 := <-ev, <-ev; e1 != "leftovers" || e2 != "files" || len(drain(ev)) != 0 {
		t.Fatalf("Now after start: %s %s", e1, e2)
	}
}

func TestSweeperEndsDuringTheStartDelay(t *testing.T) {
	t.Parallel()
	s, _, _, ev, durs, _ := fakeSweeper()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.Run(ctx)
	if s.Started() || len(drain(ev)) != 0 || len(*durs) != 1 {
		t.Fatalf("ran after a cancel in the delay: started %v, clock %v", s.Started(), *durs)
	}
}

// Started reports whether the start delay is over.
func (s *Sweeper) Started() bool { return s.started.Load() }
