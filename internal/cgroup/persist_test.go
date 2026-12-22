package cgroup

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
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
	now = now.Add(ServiceNoticeEvery)
	if open().Notice("t_a", c) == "" {
		t.Fatal("not told again after serviceNoticeEvery")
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
	j2.CostTable().Learn(learn.Run{Class: "acme: make test", Demand: 1, Peak: 1000, Wall: 20})
	if l, ok := j2.Learned("acme: make test"); !ok || l.Peak != 1200 {
		t.Fatalf("peak after restart = %d (ok=%t), want 1200", l.Peak, ok)
	}
}
