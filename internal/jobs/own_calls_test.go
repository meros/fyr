package jobs

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// SPEC V0.job-class-own-calls: a short foreground helper run inside a hold that a
// background job of the same thread keeps is not the hold's class: the
// background job's 380 s and 4 GB are learned under its own class, never the
// helper's.
func TestJobsHelperInsideBackgroundHoldNotBlamed(t *testing.T) {
	t.Parallel()
	sig := resource.Signals{CPU: 8, Memory: 32 << 30}
	j := &Jobs{}
	p := slots.New(1)
	p.Acquire("t_a", resource.Test)
	t0 := p.Snapshot().Held[0].Since
	now := t0
	j.Now = func() time.Time { return now }

	j.SawCall("t_a", "tu_bg", "make test", true)
	mem := func(m uint64) map[string]cgroup.Reading { return map[string]cgroup.Reading{"t_a": {Mem: m}} }
	j.Tick(nil, mem(100<<20), p.Snapshot(), nil, nil, now)
	for s := 5; s <= 380; s += 5 {
		now = t0.Add(time.Duration(s) * time.Second)
		if s == 200 {
			j.SawCall("t_a", "tu_helper", "local-mark review", false)
			now = now.Add(time.Second)
			j.CallDone("t_a", "tu_helper")
		}
		j.Tick(nil, mem(100<<20+uint64(s)*(4<<30)/380), p.Snapshot(), nil, nil, now)
	}
	p.Release("t_a")
	j.Tick(nil, nil, p.Snapshot(), nil, nil, now.Add(5*time.Second))

	if l, ok := j.Learned("local-mark review"); ok {
		t.Fatalf("helper learned the background job's run: %+v", l)
	}
	l, ok := j.Learned("make test")
	if !ok || l.Peak < 3<<30 || l.WallP90() < 300 {
		t.Fatalf("background job not learned from its hold: %+v ok=%v", l, ok)
	}
	if j.TinyMemory("make test", sig) {
		t.Fatal("a 4 GB job proves tiny memory")
	}
}

// V0.job-class-own-calls: a helper mis-learned before (multi-GB peak,
// multi-minute walls from another job's hold) recovers by its own runs: three
// instant tiny runs in a row prove tiny memory, without a reset. A real heavy
// class is not made tiny by one quick run, and a heavy run ends a streak.
func TestLearnedTinyStreakRecoversMislearnedHelper(t *testing.T) {
	t.Parallel()
	sig := resource.Signals{CPU: 8, Memory: 32 << 30}
	j := &Jobs{}
	j.CostTable().Put("local-mark review", resource.Learned{Demand: 1.2, Peak: 4300 << 20, Walls: []float64{380, 360, 1, 400}, Runs: 19})
	if j.TinyMemory("local-mark review", sig) {
		t.Fatal("precondition: the mis-learned helper is not tiny")
	}
	ownRun := func(class string, wall time.Duration, peak uint64) {
		p := slots.New(1)
		p.Acquire("t_a", resource.Test)
		t0 := p.Snapshot().Held[0].Since
		now := t0
		j.Now = func() time.Time { return now }
		j.SawCall("t_a", "tu_"+class, class, false)
		j.Tick(nil, map[string]cgroup.Reading{"t_a": {Mem: 100 << 20}}, p.Snapshot(), nil, nil, now)
		now = t0.Add(wall)
		j.CallDone("t_a", "tu_"+class)
		j.Tick(nil, map[string]cgroup.Reading{"t_a": {Mem: 100<<20 + peak}}, p.Snapshot(), nil, nil, now)
		p.Release("t_a")
		j.Tick(nil, nil, p.Snapshot(), nil, nil, now.Add(time.Second))
	}
	for i := range 3 {
		if j.TinyMemory("local-mark review", sig) {
			t.Fatalf("tiny after %d own runs, want after 3", i)
		}
		ownRun("local-mark review", time.Second, 30<<20)
	}
	if !j.TinyMemory("local-mark review", sig) {
		l, _ := j.Learned("local-mark review")
		t.Fatalf("three 1 s, 30 MB runs did not prove tiny memory: %+v", l)
	}

	// A real heavy job: one quick cached run does not make it tiny.
	j.CostTable().Put("go build", resource.Learned{Demand: 4, Peak: 6 << 30, Walls: []float64{90, 120}, Runs: 5})
	ownRun("go build", 2*time.Second, 20<<20)
	if j.TinyMemory("go build", sig) {
		t.Fatal("one quick run made a 6 GB class tiny")
	}
	// And a heavy run ends a helper's streak.
	ownRun("local-mark review", 60*time.Second, 3<<30)
	if j.TinyMemory("local-mark review", sig) {
		t.Fatal("a 3 GB run did not end the tiny streak")
	}
}
