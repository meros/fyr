package cgroup

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
	"github.com/meros/fyr/internal/slots"
)

// V0.persist-runtime-state: when a leftover was first seen and since when a
// thread is idle survive a restart, so a restart does not start the grace
// and the idle limit again.
func TestLeftoverTimersSurviveRestart(t *testing.T) {
	t.Parallel()
	now := time.Now()
	db := kv{}
	l := &Leftovers{KV: db, Now: func() time.Time { return now }}
	l.loadLocked()
	l.seen = map[string]time.Time{"cg/1": now.Add(-10 * time.Minute)}
	l.idleSince = map[string]time.Time{"t_a": now.Add(-5 * time.Minute), "t_old": now.Add(-leftoverTimerTTL - time.Minute)}
	l.saveTimersLocked()

	l2 := &Leftovers{KV: db, Now: func() time.Time { return now }}
	l2.loadLocked()
	if !l2.seen["cg/1"].Equal(now.Add(-10*time.Minute)) || !l2.idleSince["t_a"].Equal(now.Add(-5*time.Minute)) {
		t.Fatalf("after restart: seen %v idle %v", l2.seen, l2.idleSince)
	}
	if _, ok := l2.idleSince["t_old"]; ok {
		t.Fatal("a stamp older than a day came back")
	}
}

// V0.survive-update: a thread told about its compose containers is not told
// again because fyrd restarted, only after serviceNoticeEvery.
func TestServiceNoticeSurvivesRestart(t *testing.T) {
	t.Parallel()
	now := time.Now()
	db := kv{}
	c := resource.Capacity{Memory: 10 << 30}
	open := func() *Services {
		s := &Services{KV: db, Now: func() time.Time { return now }}
		s.pub.Store(&map[string][]Service{"t_a": {{Name: "compose acme", Project: "acme", Containers: 4 << 30}}})
		return s
	}
	if open().Notice("t_a", c) == "" {
		t.Fatal("no notice for 4 GiB of containers")
	}
	if got := open().Notice("t_a", c); got != "" {
		t.Fatalf("told again after a restart: %q", got)
	}
	now = now.Add(serviceNoticeEvery)
	if open().Notice("t_a", c) == "" {
		t.Fatal("not told again after serviceNoticeEvery")
	}
}

// V0.job-class-restart (#543), V0.persist-runtime-state: a job holding a slot
// across a fyrd restart keeps its heavy-command class, its SizeOf memory limit
// and its cost attribution, even past seenFor while held; expired non-held
// entries are pruned past seenFor.
func TestJobClassSurvivesRestart(t *testing.T) {
	t.Parallel()
	o, _ := fakeFS(t, "0::/"+unit+"\n")
	tr := Setup(o)
	td := threadOf(tr, "t_a")
	cg := func(usec int, mem uint64) {
		write(t, filepath.Join(td, "cpu.stat"), fmt.Sprintf("usage_usec %d\n", usec))
		write(t, filepath.Join(td, "memory.current"), fmt.Sprint(mem))
	}
	cg(1_000_000, 1<<30)

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	db := kv{}
	proj := func(id string) string {
		if id == "t_a" || id == "t_old" {
			return "acme"
		}
		return ""
	}

	// Pre-learn "acme: make test" so SizeOf has a memory limit to return.
	seed := &Jobs{KV: db, Now: func() time.Time { return now }}
	seed.costTable().Learn(learn.Run{Class: "acme: make test", Demand: 2, Cores: 2, Peak: 2 << 30, Wall: 60})

	// Before restart: t_a holds a slot running "make test"; t_old saw a command
	// without holding a slot.
	pool1 := slots.Open(2, db)
	pool1.Now = func() time.Time { return now }
	j1 := &Jobs{KV: db, Project: proj, Now: func() time.Time { return now }}
	s1 := &Sampler{Tree: tr, Proc: t.TempDir(), Cores: 4, Slots: pool1, Jobs: j1, Now: func() time.Time { return now }}

	pool1.Acquire("t_a", resource.Test)
	j1.Saw("t_a", "make test")
	j1.Saw("t_old", "go test")
	s1.Tick()

	// Advance past half of seenFor while t_a still holds the slot, then restart
	// past seenFor from the original Saw so t_old expires while live t_a stays.
	now = now.Add(seenFor/2 + time.Minute)
	cg(20_000_000, 2<<30)
	s1.Tick()

	now = now.Add(seenFor/2 + time.Minute) // now > seenFor since original Saw
	// Simulate fyrd restart: new pool and new Jobs on the same KV store.
	pool2 := slots.Open(2, db)
	pool2.Now = func() time.Time { return now }
	j2 := &Jobs{KV: db, Project: proj, Now: func() time.Time { return now }}
	j2.RefreshProjects([]string{"t_a", "t_old"})

	// Before the first tick after restart: ClassOf and SizeOf must know t_a's
	// exact class and learned peak, while expired t_old falls back to its kind.
	if got := j2.ClassOf("t_a", resource.Test); got != "acme: make test" {
		t.Fatalf("ClassOf after restart = %q, want %q", got, "acme: make test")
	}
	if z := j2.SizeOf("t_a", false); !z.Known || z.Class != "acme: make test" || z.Peak != 2<<30 {
		t.Fatalf("SizeOf after restart = %+v, want known acme: make test peak %d", z, uint64(2<<30))
	}
	if got := j2.ClassOf("t_old", resource.Test); got != "acme: test" {
		t.Fatalf("expired ClassOf = %q, want fallback %q", got, "acme: test")
	}
	if z := j2.SizeOf("t_old", false); z.Known || z.Class != "" {
		t.Fatalf("expired SizeOf = %+v, want empty", z)
	}

	// Resume ticking on the restarted daemon, run t_a to completion, and verify
	// live class, recorded class and cost attribution all stay "acme: make test".
	s2 := &Sampler{Tree: tr, Proc: t.TempDir(), Cores: 4, Slots: pool2, Jobs: j2, Now: func() time.Time { return now }}
	cg(40_000_000, 1<<30)
	s2.Tick()
	if got := j2.Live("t_a"); got != "make test" {
		t.Fatalf("Live after restart tick = %q, want %q", got, "make test")
	}
	now = now.Add(30 * time.Second)
	cg(100_000_000, 3<<30)
	s2.Tick()
	pool2.Release("t_a")
	now = now.Add(5 * time.Second)
	s2.Tick()

	recs := j2.Records()
	if len(recs) != 1 || recs[0].Class != "acme: make test" {
		t.Fatalf("records after restart = %+v, want one acme: make test", recs)
	}
	if l, ok := j2.Learned("acme: make test"); !ok || l.Runs != 2 {
		t.Fatalf("learned acme: make test = %+v (ok=%v), want 2 runs", l, ok)
	}
	if l, ok := j2.Learned("acme: test"); ok {
		t.Fatalf("cost attributed to fallback kind class acme: test: %+v", l)
	}

	// After release and seenFor, tick prunes t_a from persisted seen state too.
	now = now.Add(seenFor + time.Minute)
	s2.Tick()
	j3 := &Jobs{KV: db, Project: proj, Now: func() time.Time { return now }}
	j3.RefreshProjects([]string{"t_a"})
	if got := j3.ClassOf("t_a", resource.Test); got != "acme: test" {
		t.Fatalf("after release and seenFor expiry, ClassOf = %q, want fallback %q", got, "acme: test")
	}
	if db["slot-seen"] != "" {
		t.Fatalf("persisted slot-seen not cleared after all entries expired: %q", db["slot-seen"])
	}
}

// V0.persist-rerun-state: a pending ×1.2 peak raise on a class with no learned
// peak yet survives a fyrd restart through Jobs' KV table and applies to the
// first measured peak after restart.
func TestJobsPendingPeakRaiseSurvivesRestart(t *testing.T) {
	t.Parallel()
	db := kv{}
	j1 := &Jobs{KV: db}
	if j1.RaisePeak("acme: make test", 1.2) {
		t.Fatal("raised an unknown class immediately")
	}
	j2 := &Jobs{KV: db}
	j2.costTable().Learn(learn.Run{Class: "acme: make test", Demand: 1, Peak: 1000, Wall: 20})
	if l, ok := j2.Learned("acme: make test"); !ok || l.Peak != 1200 {
		t.Fatalf("peak after restart = %d (ok=%t), want 1200", l.Peak, ok)
	}
}
