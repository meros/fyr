package guard

import (
	"slices"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.guard-priority: the memory guard follows the project priority. These
// cover each place that picks what to freeze, wake or end; the load
// simulation's rank rows cover it end to end.

// The low project's job is frozen though it is the oldest hold and grew
// least: the keeper is the oldest hold of the highest rank.
func TestGuardPriorityFreezesTheLowJobFirst(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"lo": 1e9, "hi": 5e9, "n": 3e9}, rank: map[string]int{"lo": -1, "hi": 1}}
	in := inputs(v, critical(), hold("lo", time.Hour), hold("hi", time.Minute), hold("n", 2*time.Minute))
	st := Run(in, State{}, (&host{ok: true, sig: critical()}).apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "lo" {
		t.Fatalf("frozen %+v, want lo", st.Frozen)
	}
	// With lo frozen, normal goes next, never the high one.
	in = inputs(v, critical(), hold("lo", time.Hour), hold("hi", time.Minute), hold("n", 2*time.Minute))
	in.Now = t0.Add(AddFreezeAfter + time.Second)
	st = Run(in, st, (&host{ok: true, sig: critical()}).apply)
	if len(st.Frozen) != 2 || st.Frozen[1].Owner != "n" {
		t.Fatalf("frozen %+v, want lo then n", st.Frozen)
	}
}

// Of two holds, the high one runs even when it is the newer one; of equal
// ranks the oldest runs, as before.
func TestGuardPriorityKeepsTheOldestOfTheHighestRank(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"lo": 1e9, "hi": 5e9}, rank: map[string]int{"lo": -1, "hi": 1}}
	st := Run(inputs(v, critical(), hold("lo", time.Hour), hold("hi", time.Minute)), State{}, (&host{ok: true, sig: critical()}).apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "lo" {
		t.Fatalf("frozen %+v, want lo", st.Frozen)
	}
	v.rank = nil
	st = Run(inputs(v, critical(), hold("lo", time.Hour), hold("hi", time.Minute)), State{}, (&host{ok: true, sig: critical()}).apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "hi" {
		t.Fatalf("frozen %+v, want the newer hold of equal ranks", st.Frozen)
	}
}

// Undeclared work goes before a job of its own rank or a higher one, as
// before, but not before a job of a lower rank.
func TestGuardPriorityUndeclaredWorkWaitsForALowerJob(t *testing.T) {
	flag := []resource.Undeclared{{Thread: "u", Since: t0.Add(-time.Minute), MemOver: true, Mem: 4e9, Command: "cargo build"}}
	v := &fakeView{growth: map[string]uint64{"lo": 3e9}, rank: map[string]int{"hi": 1, "u": 1, "lo": -1}}
	in := inputs(v, critical(), hold("hi", time.Hour), hold("lo", time.Minute))
	in.Flags = flag
	st := Run(in, State{}, (&host{ok: true, sig: critical()}).apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "lo" || st.Frozen[0].Undeclared {
		t.Fatalf("frozen %+v, want lo's job", st.Frozen)
	}
	// One low job and high undeclared work: the job is frozen, though it is
	// the only hold; the high work is what runs.
	in = inputs(v, critical(), hold("lo", time.Hour))
	in.Flags = flag
	st = Run(in, State{}, (&host{ok: true, sig: critical()}).apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "lo" || st.Frozen[0].Undeclared {
		t.Fatalf("frozen %+v, want lo's job", st.Frozen)
	}
	// Low undeclared work beside a high job goes first, as before.
	v.rank = map[string]int{"hi": 1, "u": -1}
	in = inputs(v, critical(), hold("hi", time.Hour), hold("lo", time.Minute))
	in.Flags = flag
	st = Run(in, State{}, (&host{ok: true, sig: critical()}).apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "u" || !st.Frozen[0].Undeclared {
		t.Fatalf("frozen %+v, want u's work", st.Frozen)
	}
}

// Of two flagged threads, the lower rank is frozen, not the newer one.
func TestGuardPriorityFreezesTheLowUndeclaredWork(t *testing.T) {
	v := &fakeView{rank: map[string]int{"old": -1, "new": 1}}
	in := inputs(v, critical())
	in.Flags = []resource.Undeclared{
		{Thread: "old", Since: t0.Add(-time.Hour), MemOver: true, Mem: 4e9},
		{Thread: "new", Since: t0.Add(-time.Minute), MemOver: true, Mem: 4e9},
	}
	in.Running = []string{"old", "new"}
	st := Run(in, State{}, (&host{ok: true, sig: critical()}).apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "old" {
		t.Fatalf("frozen %+v, want old (low)", st.Frozen)
	}
}

// The high freeze wakes first, though it was frozen later.
func TestGuardPriorityWakesTheHighFreezeFirst(t *testing.T) {
	v := &fakeView{rank: map[string]int{"lo": -1, "hi": 1}}
	tk := &tick{in: Inputs{View: v}}
	keep := []Frozen{{Owner: "lo"}, {Owner: "n"}, {Owner: "hi"}, {Owner: "hi2"}}
	v.rank["hi2"] = 1
	if i := tk.wakeFirst(keep); keep[i].Owner != "hi" {
		t.Fatalf("wakes %s first", keep[i].Owner)
	}
	if i := tk.wakeFirst(keep[:2]); keep[i].Owner != "n" {
		t.Fatalf("wakes %s first", keep[i].Owner)
	}
	if i := (&tick{in: Inputs{View: &fakeView{}}}).wakeFirst(keep); i != 0 {
		t.Fatalf("of equal ranks wakes %d, not the oldest", i)
	}
}

// Before oomd the low work is ended first, frozen or running, and the high
// work is the one that always runs.
func TestGuardPriorityEndsTheLowWorkBeforeOomd(t *testing.T) {
	v := &fakeView{mem: map[string]uint64{"hi": 9e9, "lo": 2e9, "lo2": 1e9}, rank: map[string]int{"hi": 1, "hi0": 1, "lo": -1, "lo2": -1}}
	in := endInputs(v, overOomdSig(), hold("hi0", time.Hour), hold("hi", time.Minute), hold("lo", 2*time.Minute))
	h := &host{ok: true, kill: 2, sig: overOomdSig()}
	Run(in, State{OverOomd: t0.Add(-time.Minute)}, h.apply)
	if !slices.ContainsFunc(h.applied, func(d Decision) bool { return d.Kind == Kill && d.Thread == "lo" }) {
		t.Fatalf("did not end lo's job: %+v", h.kinds())
	}
	// Frozen: the low one first, though the high one holds more.
	in = endInputs(v, overOomdSig(), hold("hi0", time.Hour))
	st0 := State{Frozen: []Frozen{{Owner: "hi", At: t0.Add(-time.Minute), Undeclared: true}, {Owner: "lo2", At: t0.Add(-time.Minute), Undeclared: true}}, Short: true, OverOomd: t0.Add(-OomdEndAfter)}
	h = &host{ok: true, kill: 2, sig: overOomdSig()}
	Run(in, st0, h.apply)
	if !slices.ContainsFunc(h.applied, func(d Decision) bool { return d.Kind == Kill && d.Thread == "lo2" }) {
		t.Fatalf("did not end lo2's frozen work: %+v", h.applied)
	}
	// The low one is ended even when it is the oldest: the oldest of the
	// highest rank runs.
	v.mem = map[string]uint64{"lo": 2e9, "hi": 1e9}
	in = endInputs(v, overOomdSig(), hold("lo", time.Hour), hold("hi", time.Minute))
	h = &host{ok: true, kill: 2, sig: overOomdSig()}
	Run(in, State{OverOomd: t0.Add(-time.Minute)}, h.apply)
	if !slices.ContainsFunc(h.applied, func(d Decision) bool { return d.Kind == Kill && d.Thread == "lo" }) {
		t.Fatalf("did not end the oldest, low job: %+v", h.kinds())
	}
}
