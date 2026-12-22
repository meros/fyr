package jobs

import (
	"os"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// ownHost is a Jobs on a clock and a thread reading the test moves.
func ownHost() (j *Jobs, now *time.Time, r *cgroup.Reading) {
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	now, r = &at, &cgroup.Reading{HasCPU: true, HasStall: true, Mem: 400 << 20}
	j = &Jobs{Project: func(string) string { return "acme" }, Now: func() time.Time { return *now }}
	j.Meter = func(string, bool) (cgroup.Reading, *os.File, bool) { return *r, nil, true }
	return j, now, r
}

// V0.short-class: a command teaches its class from its own start to its own
// end: neither the wait at the gate, nor the hold's tail, nor a tick is in it.
// A run that no tick saw teaches too.
func TestACommandTeachesItsOwnRun(t *testing.T) {
	j, now, r := ownHost()
	j.SawCall("t_a", "tu1", "yarn fix", false)
	*now = now.Add(4 * time.Minute) // it waited at the gate
	r.CPU += 90e6
	j.CallStarted("t_a", "tu1")
	*now = now.Add(10 * time.Second)
	r.CPU, r.Stall, r.Mem = r.CPU+13e6, r.Stall+5e6, r.Mem+900<<20
	j.CallDone("t_a", "tu1")
	l, ok := j.Learned("acme: yarn fix")
	if !ok || l.Own != 1 || l.Walls[0] != 10 || l.Demand != 2.6 || l.Peak != 900<<20 {
		t.Fatalf("learned %+v %v: want 10 s, 1.3 cores half stalled, 900 MB", l, ok)
	}
	if recs := j.Records(); len(recs) != 1 || recs[0].Wall != 10 || recs[0].Class != "acme: yarn fix" {
		t.Fatalf("records %+v", recs)
	}
	j.CallDone("t_a", "tu1") // twice is once
	if l, _ := j.Learned("acme: yarn fix"); l.Runs != 1 {
		t.Fatalf("one run taught %d times", l.Runs)
	}
}

// V0.short-class: the hold of a command that taught its own run adds nothing,
// however long the pool kept it.
func TestTheHoldDoesNotTeachAgain(t *testing.T) {
	j, now, r := ownHost()
	p := slots.New(1)
	p.Now = func() time.Time { return *now }
	p.Acquire("t_a", resource.Test)
	tick := func() { j.Tick(nil, map[string]cgroup.Reading{"t_a": *r}, p.Snapshot(), nil, nil, *now) }
	j.SawCall("t_a", "tu1", "tsc", false)
	j.CallStarted("t_a", "tu1")
	tick()
	*now = now.Add(4 * time.Second)
	r.CPU += 8e6
	j.CallDone("t_a", "tu1")
	*now = now.Add(2 * time.Minute)
	tick()
	p.Release("t_a")
	tick()
	if l, _ := j.Learned("acme: tsc"); l.Runs != 1 || l.Walls[0] != 4 {
		t.Fatalf("the hold taught again: %+v", l)
	}
}

// V0.short-class: a helper beside a background job learns its own wall, and
// the job's CPU and memory are no more than a bound; the job's hold does not
// count as its own clean run either.
func TestAHelperBesideAJobIsShared(t *testing.T) {
	j, now, r := ownHost()
	for i := range resource.OwnRuns {
		id := string(rune('a' + i))
		j.SawCall("t_a", id, "post-status", false)
		j.CallStarted("t_a", id)
		*now = now.Add(2 * time.Second)
		r.CPU += 2e5
		j.CallDone("t_a", id)
	}
	before, _ := j.Learned("acme: post-status")
	p := slots.New(1)
	p.Now = func() time.Time { return *now }
	p.Acquire("t_a", resource.Test)
	j.SawCall("t_a", "bg", "make test", true)
	j.CallStarted("t_a", "bg")
	tick := func() { j.Tick(nil, map[string]cgroup.Reading{"t_a": *r}, p.Snapshot(), nil, nil, *now) }
	tick()
	j.SawCall("t_a", "tu", "post-status", false)
	j.CallStarted("t_a", "tu")
	*now = now.Add(5 * time.Second)
	r.CPU, r.Mem = r.CPU+20e6, r.Mem+2<<30
	j.CallDone("t_a", "tu")
	after, _ := j.Learned("acme: post-status")
	if after.Runs != before.Runs+1 || after.Walls[len(after.Walls)-1] != 5 || after.Demand > before.Demand || after.Peak > before.Peak {
		t.Fatalf("the job's use taught the helper: %+v then %+v", before, after)
	}
	*now = now.Add(55 * time.Second)
	r.CPU += 200e6
	tick()
	// The job is over; the pool keeps its hold until the sweep.
	*now = now.Add(2 * time.Minute)
	tick()
	p.Release("t_a")
	tick()
	l, ok := j.Learned("acme: make test")
	if !ok || l.Own != 0 || l.Peak != 2<<30 || l.Walls[0] != 60 {
		t.Fatalf("the background job learned %+v %v, want its 60 s", l, ok)
	}
}

// V0.short-class: a denied command never started, so it teaches nothing.
func TestADeniedCommandTeachesNothing(t *testing.T) {
	j, now, _ := ownHost()
	j.SawCall("t_a", "tu1", "make test", false)
	*now = now.Add(10 * time.Minute)
	j.CallDone("t_a", "tu1")
	if _, ok := j.Learned("acme: make test"); ok {
		t.Fatal("learned from a denied command")
	}
}

func TestIdleHoldIsTheSweeps(t *testing.T) {
	if idleHold != guard.SlotIdle {
		t.Fatalf("idleHold %v, guard.SlotIdle %v", idleHold, guard.SlotIdle)
	}
}
