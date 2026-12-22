package cgroup

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/learn"
)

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
