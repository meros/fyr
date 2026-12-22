package cgroup

import (
	"testing"

	"github.com/meros/fyr/internal/learn"
)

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
