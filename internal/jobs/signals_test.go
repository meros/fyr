// Decision 0029 slice S1 (#185): the host's capacity and the portable signals (slowdown, memory headroom as a share,
// the memory stall level), read by the provider the host supports, and a record per slot hold. The cgroupfs and /proc
// here are plain directories.
package jobs

import (
	"testing"

	"github.com/meros/fyr/internal/learn"
)

// Decision 0029 S3 (#187): each finished record teaches its class: an EMA of demand (half weight when starved), a
// decaying max of the peak, the last ten wall times; kept in the store; Reset forgets a class. A waiting thread's
// class is the heavy command it named (slot_acquire's command or the refused one).
func TestS3JobsLearnPerClass(t *testing.T) {
	t.Parallel()
	store := kv{}
	j := &Jobs{KV: store, Project: func(string) string { return "fyr" }}
	rec := func(class string, demand, cores float64, peak uint64, wall float64) {
		j.CostTable().Learn(learn.Run{Class: class, Demand: demand, Cores: cores, Peak: peak, Wall: wall}) // as finish does
	}
	rec("fyr: make test", 2, 2, 4<<30, 100)
	rec("fyr: make test", 3, 3, 2<<30, 120)
	l, ok := j.Learned("fyr: make test")
	four := float64(4 << 30)
	if !ok || l.Runs != 2 || l.Demand != 3 || l.Peak != uint64(0.9*four) {
		t.Fatalf("after two runs %+v", l)
	}
	rec("fyr: make test", 4.3, 1, 1<<30, 300) // starved (4.3×): half weight, 0.85·3 + 0.15·4.3
	if l, _ := j.Learned("fyr: make test"); l.Demand != 3.2 || l.WallP90() != 300 {
		t.Fatalf("a starved run %+v p90 %v", l, l.WallP90())
	}
	rec("fyr: make test", 1, 1, 1<<30, 100) // a light run: the high decays, 0.9·3.2
	if l, _ := j.Learned("fyr: make test"); l.Demand != 2.88 {
		t.Fatalf("a light run %+v", l)
	}
	j2 := &Jobs{KV: store}
	if l, ok := j2.Learned("fyr: make test"); !ok || l.Runs != 4 {
		t.Fatalf("not kept %+v", l)
	}
	if !j2.Reset("fyr: make test") {
		t.Fatal("reset")
	}
	if _, ok := (&Jobs{KV: store}).Learned("fyr: make test"); ok {
		t.Fatal("reset not kept")
	}
	// A waiting thread named its job: its class, else its kind.
	j.RefreshProjects([]string{"t_w", "t_x"})
	j.Saw("t_w", "yarn screenshot:diff")
	if c := j.ClassOf("t_w", "e2e"); c != "fyr: yarn screenshot:diff" {
		t.Fatalf("class of a waiter %q", c)
	}
	if c := j.ClassOf("t_x", "test"); c != "fyr: test" {
		t.Fatalf("class by kind %q", c)
	}
}

// Decision 0029 S3 with #206's lock order: ClassOf runs under the pool's lock (Admit, Backfill, Cost), so it never
// calls Project (the engine); it reads the names Tick cached outside every lock.
func TestS3ClassOfReadsCachedProjectNames(t *testing.T) {
	t.Parallel()
	calls := 0
	j := &Jobs{KV: kv{}, Project: func(id string) string { calls++; return "fyr" }}
	if c := j.ClassOf("t_a", "test"); c != "test" || calls != 0 {
		t.Fatalf("before a refresh: %q, %d calls", c, calls)
	}
	j.RefreshProjects([]string{"t_a"})
	j.Saw("t_a", "make test")
	if c := j.ClassOf("t_a", "test"); c != "fyr: make test" || calls != 1 {
		t.Fatalf("after: %q, %d calls", c, calls)
	}
}
