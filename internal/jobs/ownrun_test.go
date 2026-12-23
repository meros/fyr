package jobs

import (
	"os"
	"path/filepath"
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
	j.Meter = func(_ string, start bool) (cgroup.Reading, *peakMeter, bool) {
		if !start {
			return *r, nil, true
		}
		base := r.Mem
		return *r, &peakMeter{grew: func() uint64 { return max(r.Mem, base) - base }, close: func() {}}, true
	}
	return j, now, r
}

// a command teaches its class from its own start to its own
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

// the hold of a command that taught its own run adds nothing,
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

// a helper beside a background job learns its own wall, and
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

// a denied command never started, so it teaches nothing.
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

// tickOf is a tick of j over p's holds.
func tickOf(j *Jobs, p *slots.Pool, now *time.Time, r *cgroup.Reading) func() {
	return func() { j.Tick(nil, map[string]cgroup.Reading{"t_a": *r}, p.Snapshot(), nil, nil, *now) }
}

// a command that waits at the gate runs nothing: the hold it
// waits beside is not its, and it is measured by itself once it starts, also
// when that hold ended meanwhile.
func TestAQueuedCommandIsNotTheHoldsAndIsMeasuredLater(t *testing.T) {
	j, now, r := ownHost()
	p := slots.New(1)
	p.Now = func() time.Time { return *now }
	tick := tickOf(j, p, now, r)
	p.Acquire("t_a", resource.Test)
	j.SawCall("t_a", "tu_wait", "make test", false) // asked first, still at the gate
	j.SawCall("t_a", "tu_run", "go vet", false)
	j.CallStarted("t_a", "tu_run")
	tick()
	if c := j.Live("t_a"); c != "go vet" {
		t.Fatalf("the hold is %q's, which waits", c)
	}
	*now = now.Add(20 * time.Second)
	r.CPU += 40e6
	r.Mem += 800 << 20
	j.CallDone("t_a", "tu_run")
	p.Release("t_a")
	tick()
	if l, ok := j.Learned("acme: make test"); ok {
		t.Fatalf("a waiting command learned another's run: %+v", l)
	}
	*now = now.Add(time.Minute)
	p.Acquire("t_a", resource.Test)
	j.CallStarted("t_a", "tu_wait")
	tick()
	*now = now.Add(90 * time.Second)
	r.CPU += 90e6
	j.CallDone("t_a", "tu_wait")
	p.Release("t_a")
	tick()
	for class, wall := range map[string]float64{"acme: go vet": 20, "acme: make test": 90} {
		if l, _ := j.Learned(class); l.Runs != 1 || l.Own != 1 || l.Walls[0] != wall {
			t.Errorf("%s learned %+v, want one own run of %v s", class, l, wall)
		}
	}
}

// a grow's grant replaces the hold under a running command;
// the command is still measured whole, once.
func TestACommandOutlivesAReplacedHold(t *testing.T) {
	j, now, r := ownHost()
	p := slots.New(1)
	p.Now = func() time.Time { return *now }
	tick := tickOf(j, p, now, r)
	p.Acquire("t_a", resource.Test)
	j.SawCall("t_a", "tu", "make test", false)
	j.CallStarted("t_a", "tu")
	tick()
	*now = now.Add(30 * time.Second)
	r.CPU += 60e6
	tick()
	p.Release("t_a")
	p.Acquire("t_a", resource.Test)
	tick()
	*now = now.Add(30 * time.Second)
	r.CPU += 60e6
	j.CallDone("t_a", "tu")
	p.Release("t_a")
	tick()
	if l, _ := j.Learned("acme: make test"); l.Runs != 1 || l.Own != 1 || l.Walls[0] != 60 || l.Demand != 2 {
		t.Fatalf("learned %+v, want one own run of 60 s at 2 cores", l)
	}
}

// without a peak a run is no own run: what it held at its end
// says nothing of its highest.
func TestARunWithoutAPeakIsNotItsOwn(t *testing.T) {
	j, now, r := ownHost()
	j.Meter = func(string, bool) (cgroup.Reading, *peakMeter, bool) { return *r, nil, true }
	j.SawCall("t_a", "tu", "make test", false)
	j.CallStarted("t_a", "tu")
	*now = now.Add(10 * time.Second)
	r.CPU += 20e6
	j.CallDone("t_a", "tu")
	if l, _ := j.Learned("acme: make test"); l.Runs != 1 || l.Own != 0 {
		t.Fatalf("%+v", l)
	}
}

// the peak is read from the leaves Fyr owns, cli/ from its
// use at the start and a job/ made for the run in full; a thread without a
// cli/ has no peak.
func TestThePeakIsTheLeaves(t *testing.T) {
	dir := t.TempDir()
	write := func(leaf, file, v string) {
		t.Helper()
		os.MkdirAll(filepath.Join(dir, leaf), 0o755)
		if err := os.WriteFile(filepath.Join(dir, leaf, file), []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if leafPeak(dir) != nil {
		t.Fatal("a peak without a cli/")
	}
	write("cli", "memory.peak", "100\n")
	write("cli", "memory.current", "100\n")
	m := leafPeak(dir)
	if m == nil {
		t.Fatal("no peak")
	}
	defer m.close()
	write("cli", "memory.peak", "350\n")
	write("job", "memory.peak", "4000\n")
	if g := m.grew(); g != 4250 {
		t.Fatalf("grew %d, want 250 in cli/ and 4000 in job/", g)
	}
}

// a run the guard froze for part of its wall teaches the demand it
// had while it could run: a freeze is no lower demand, else each freeze
// teaches a smaller class (V0.job-cpu-uncapped).
func TestAFrozenRunTeachesItsDemandOverTheTimeItRan(t *testing.T) {
	j, now, r := ownHost()
	j.SawCall("t_a", "tu1", "cargo build", false)
	j.CallStarted("t_a", "tu1")
	*now = now.Add(100 * time.Second)
	// 50 s frozen of 100 s: it ran 50 s, on 4 cores.
	r.CPU, r.Frozen = r.CPU+200e6, r.Frozen+50e6
	j.CallDone("t_a", "tu1")
	l, ok := j.Learned("acme: cargo build")
	if !ok || l.Demand != 4 || l.Walls[0] != 100 {
		t.Fatalf("learned %+v %v: want demand 4 over the 50 s it ran, wall 100 s", l, ok)
	}
	if recs := j.Records(); len(recs) != 1 || recs[0].Cores != 4 {
		t.Fatalf("records %+v: want 4 cores while it ran", recs)
	}
}

// a hold the guard froze for most of its wall still teaches the cores it
// used while it ran.
func TestAFrozenHoldTeachesItsDemandOverTheTimeItRan(t *testing.T) {
	j, now, r := ownHost()
	p := slots.New(1)
	p.Now = func() time.Time { return *now }
	p.Acquire("t_a", resource.Test)
	tick := func() { j.Tick(nil, map[string]cgroup.Reading{"t_a": *r}, p.Snapshot(), nil, nil, *now) }
	j.Saw("t_a", "make test")
	tick()
	for range 10 {
		*now = now.Add(10 * time.Second)
		r.CPU, r.Frozen = r.CPU+20e6, r.Frozen+5e6 // 2 cores for the 5 s of each 10 it ran
		tick()
	}
	p.Release("t_a")
	tick()
	recs := j.Records()
	if len(recs) != 1 || recs[0].Cores != 4 || recs[0].Demand != 4 {
		t.Fatalf("records %+v: want 4 cores over the 50 s it ran", recs)
	}
}
