package guard

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// Tick's decisions on their own, with a fake host. The engine
// tests (and the load simulation) cover the same rules end to end.

type fakeView struct {
	growth  map[string]uint64
	mem     map[string]uint64
	service map[string]bool
	empty   map[string]bool
	units   map[string][]resource.WorkUnit
	rerun   string // the entry every class matches
	wall    time.Duration
	unknown map[string]bool
	rank    map[string]int
	away    map[string]bool // the job's memory lives outside the agents' slice
}

func (v *fakeView) Growth(th string) uint64                { return v.growth[th] }
func (v *fakeView) Mem(th string) uint64                   { return v.mem[th] }
func (v *fakeView) Service(th string) bool                 { return v.service[th] }
func (v *fakeView) Empty(th string, _ bool) bool           { return v.empty[th] }
func (v *fakeView) RootsMem(string) (uint64, bool)         { return 0, false }
func (v *fakeView) Units(th string) []resource.WorkUnit    { return v.units[th] }
func (v *fakeView) Faults(string) uint64                   { return 0 }
func (v *fakeView) FrozenUsec(string, bool) (uint64, bool) { return 0, false }
func (v *fakeView) Wall(string) (time.Duration, bool)      { return v.wall, v.wall > 0 }
func (v *fakeView) Class(string) string                    { return "make test" }
func (v *fakeView) Rerunnable(string, string) string       { return v.rerun }
func (v *fakeView) Exists(th string) bool                  { return !v.unknown[th] }
func (v *fakeView) Rank(th string) int                     { return v.rank[th] }
func (v *fakeView) Elsewhere(th string) bool               { return v.away[th] }

var t0 = time.Date(2026, 11, 20, 7, 0, 0, 0, time.UTC)

// critical is a host whose agents' memory stalls critically with 4 % free.
func critical() resource.Signals {
	return resource.Signals{Provider: "cgroups", Headroom: f(0.04), Stall: resource.StallElevated, AgentsStall: resource.StallCritical, CPU: 8, Memory: 16e9}
}

func calm() resource.Signals {
	return resource.Signals{Provider: "cgroups", Headroom: f(0.6), Stall: resource.StallOK, AgentsStall: resource.StallOK, CPU: 8, Memory: 16e9}
}

func inputs(v *fakeView, sig resource.Signals, held ...resource.Holder) Inputs {
	return Inputs{Now: t0, Signals: sig, Policy: resource.DefaultPolicy, Held: held, View: v,
		Can: Can{Guard: true, Undeclared: true, Rerun: true, Kill: true, Memory: true}}
}

// host answers the asks: ok for each freeze, kill for each kill, and the
// signals sig.
type host struct {
	ok      bool
	kill    int
	sig     resource.Signals
	gate    []string
	applied []Decision
}

func (h *host) apply(d Decision) Answer {
	h.applied = append(h.applied, d)
	switch d.Kind {
	case Freeze, FreezeUndeclared, Rotate:
		return Answer{OK: h.ok, Mem: 2e9}
	case Kill:
		return Answer{N: h.kill}
	case ReadSignals:
		return Answer{Signals: h.sig}
	case ReadGrowth:
		return Answer{Growth: map[string]uint64{}}
	case ReleaseGate:
		if len(h.gate) == 0 {
			return Answer{}
		}
		th := h.gate[0]
		h.gate = h.gate[1:]
		return Answer{Threads: []string{th}}
	}
	return Answer{}
}

func (h *host) kinds() []Kind {
	var out []Kind
	for _, d := range h.applied {
		if d.Kind != Log && d.Kind != Record {
			out = append(out, d.Kind)
		}
	}
	return out
}

func (h *host) notices(thread string) []map[string]any {
	var out []map[string]any
	for _, d := range h.applied {
		if d.Kind == Notify && d.Thread == thread {
			out = append(out, d.Args)
		}
	}
	return out
}

func hold(owner string, ago time.Duration) resource.Holder {
	return resource.Holder{Owner: owner, Kind: resource.Test, Since: t0.Add(-ago)}
}

// Tick stops at its first ask without an answer and leaves the state alone;
// given the answer it returns the same decisions first and goes on.
func TestTickWaitsForItsAsk(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"a": 1e9, "b": 3e9}}
	in := inputs(v, critical(), hold("a", time.Hour), hold("b", time.Minute))
	ds, next := Tick(in, State{})
	if !Waits(in, ds) || ds[len(ds)-1].Kind != Freeze || ds[len(ds)-1].Thread != "b" {
		t.Fatalf("not waiting at the freeze of b: %+v", ds)
	}
	if next.Short || len(next.Frozen) != 0 {
		t.Fatalf("a waiting tick changed the state: %+v", next)
	}
	in.Answers = []Answer{{OK: true, Mem: 2e9}}
	ds2, next := Tick(in, State{})
	if !reflect.DeepEqual(ds2[:len(ds)], ds) {
		t.Fatal("the answered tick did not repeat its first decisions")
	}
	if !Waits(in, ds2) || ds2[len(ds2)-1].Kind != ReadSignals { // the memory notice reads after the freezes
		t.Fatalf("want the memory notice's read next: %+v", ds2[len(ds2)-1])
	}
	_ = next
}

// The job that grew most is frozen, never the oldest hold, and its thread is
// told; a refused freeze changes nothing.
func TestTickFreezesTheJobThatGrewMost(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"a": 9e9, "b": 1e9, "c": 3e9}}
	in := inputs(v, critical(), hold("a", time.Hour), hold("b", 2*time.Minute), hold("c", time.Minute))
	h := &host{ok: true, sig: critical()}
	st := Run(in, State{}, h.apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "c" || st.Frozen[0].Mem != 2e9 || st.Frozen[0].Class != "make test" {
		t.Fatalf("frozen %+v", st.Frozen)
	}
	if !st.Short || !st.FrozeHolds["c"].Since.Equal(t0.Add(-time.Minute)) || st.FrozeHolds["c"].N != 1 {
		t.Fatalf("state %+v", st)
	}
	if n := h.notices("c"); len(n) != 1 || n[0]["paused"] == nil {
		t.Fatalf("c was not told: %+v", n)
	}
	h = &host{ok: false, sig: critical()}
	st = Run(in, State{}, h.apply)
	if len(st.Frozen) != 0 || len(st.FrozeHolds) != 0 || len(h.notices("c")) != 0 {
		t.Fatalf("a refused freeze left %+v, told %+v", st, h.notices("c"))
	}
}

// A service and a priority hold are never frozen; with one job left that
// runs, nothing is.
func TestTickNeverFreezesAServiceOrTheLastJob(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"b": 3e9}, service: map[string]bool{"b": true}}
	in := inputs(v, critical(), hold("a", time.Hour), hold("b", time.Minute))
	h := &host{ok: true, sig: critical()}
	if st := Run(in, State{}, h.apply); len(st.Frozen) != 0 || slices.Contains(h.kinds(), Freeze) {
		t.Fatalf("froze a service: %+v", st.Frozen)
	}
	in = inputs(&fakeView{}, critical(), hold("a", time.Hour))
	h = &host{ok: true, sig: critical()}
	if st := Run(in, State{}, h.apply); len(st.Frozen) != 0 {
		t.Fatalf("froze the only job: %+v", st.Frozen)
	}
}

// A job whose memory lives outside the agents' slice (a nix client whose
// builds run under nix-daemon) is passed over: freezing it frees little and
// stalls its builds. On 23 Dec the guard froze a `nix flake check -L` client
// for 4m38s, its newest and most grown hold, while the builds ran on.
func TestTickPassesOverWorkWhoseMemoryIsElsewhere(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"b": 9e8, "c": 3e8}, away: map[string]bool{"b": true}}
	in := inputs(v, critical(), hold("a", time.Hour), hold("b", time.Minute), hold("c", 2*time.Minute))
	h := &host{ok: true, sig: critical()}
	if st := Run(in, State{}, h.apply); len(st.Frozen) != 1 || st.Frozen[0].Owner != "c" {
		t.Fatalf("want c frozen, not the nix client b: %+v", st.Frozen)
	}
	// with only the keeper beside it, nothing is frozen, and the guard says why once
	in = inputs(v, critical(), hold("a", time.Hour), hold("b", time.Minute))
	h = &host{ok: true, sig: critical()}
	if st := Run(in, State{}, h.apply); len(st.Frozen) != 0 || slices.Contains(h.kinds(), Freeze) {
		t.Fatalf("froze the nix client: %+v", st.Frozen)
	}
	said := false
	for _, d := range h.applied {
		if d.Kind == Log && strings.Contains(d.Msg, "thread=b") && strings.Contains(d.Msg, "outside") {
			said = true
		}
	}
	if !said {
		t.Fatalf("the guard did not say why it passed over b: %+v", h.applied)
	}
}

// Undeclared work over its memory goes before any job, and is
// counted per episode (decision 0032).
func TestTickFreezesUndeclaredWorkFirst(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"b": 3e9}}
	in := inputs(v, critical(), hold("a", time.Hour), hold("b", time.Minute))
	in.Flags = []resource.Undeclared{{Thread: "u", Since: t0.Add(-time.Minute), MemOver: true, Mem: 4e9, Command: "cargo build"}}
	h := &host{ok: true, sig: critical()}
	st := Run(in, State{}, h.apply)
	if len(st.Frozen) != 1 || !st.Frozen[0].Undeclared || st.Frozen[0].Owner != "u" || st.Frozen[0].Cmd != "cargo build" {
		t.Fatalf("frozen %+v", st.Frozen)
	}
	if u := st.UndFroze["u"]; u.N != 1 || !u.Episode.Equal(t0.Add(-time.Minute)) {
		t.Fatalf("episode %+v", u)
	}
	if slices.Contains(h.kinds(), Freeze) {
		t.Fatal("a job was frozen beside the undeclared work in one tick")
	}
}

// flagged work that holds a share now (admitted late) is an
// admitted job, never frozen first as undeclared work: the job that grew most
// goes, as for any holders.
func TestTickNeverFreezesAdmittedFlaggedWorkFirst(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"a": 1e9, "b": 3e9, "u": 1e8}}
	in := inputs(v, critical(), hold("a", time.Hour), hold("b", time.Minute), hold("u", time.Second))
	in.Flags = []resource.Undeclared{{Thread: "u", Since: t0.Add(-time.Minute), MemOver: true, Mem: 4e9, Command: "yarn smoke", Class: "yarn smoke"}}
	h := &host{ok: true, sig: critical()}
	st := Run(in, State{}, h.apply)
	if slices.Contains(h.kinds(), FreezeUndeclared) {
		t.Fatalf("admitted work was frozen as undeclared: %+v", st.Frozen)
	}
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "b" || st.Frozen[0].Undeclared {
		t.Fatalf("frozen %+v", st.Frozen)
	}
}

// A frozen job thaws at FreezeMax when memory is calm and it fits, and its
// idle clock starts at the thaw.
func TestTickThawsAtTheLimit(t *testing.T) {
	v := &fakeView{}
	b := hold("b", time.Hour)
	in := inputs(v, calm(), hold("a", 2*time.Hour), b)
	st := State{Frozen: []Frozen{{Owner: "b", Since: b.Since.Format(time.RFC3339Nano), At: t0.Add(-FreezeMax)}}, Short: true}
	h := &host{sig: calm()}
	st = Run(in, st, h.apply)
	if len(st.Frozen) != 0 {
		t.Fatalf("still frozen %+v", st.Frozen)
	}
	want := []Kind{Thawed, Thaw, Notify, ReadSignals}
	if got := h.kinds(); !reflect.DeepEqual(got, want) {
		t.Fatalf("decisions %v want %v", got, want)
	}
	if n := h.notices("b"); n[0]["resumed"] != true {
		t.Fatalf("notice %+v", n)
	}
}

// While the agents' memory stalls critically a job past FreezeMax stays
// frozen and its thread is told once.
func TestTickKeepsPastTheLimitInACriticalStall(t *testing.T) {
	b := hold("b", time.Hour)
	in := inputs(&fakeView{}, critical(), hold("a", 2*time.Hour), b)
	st := State{Frozen: []Frozen{{Owner: "b", Since: b.Since.Format(time.RFC3339Nano), At: t0.Add(-FreezeMax)}}, Short: true}
	h := &host{sig: critical()}
	st = Run(in, st, h.apply)
	if len(st.Frozen) != 1 || !st.Frozen[0].PastMax {
		t.Fatalf("frozen %+v", st.Frozen)
	}
	if n := h.notices("b"); len(n) != 1 || n[0]["waits"] != true {
		t.Fatalf("told %+v", n)
	}
	h = &host{sig: critical()}
	Run(in, st, h.apply)
	if n := h.notices("b"); len(n) != 0 {
		t.Fatalf("told again %+v", n)
	}
}

// A rerunnable freeze that could not wake in RerunAfter is killed and its
// rerun waits at the gate; a kill that found nothing keeps the freeze.
func TestTickKillsARerunnableFreeze(t *testing.T) {
	b := hold("b", time.Hour)
	v := &fakeView{rerun: "make test"}
	in := inputs(v, critical(), hold("a", 2*time.Hour), b)
	st0 := State{Frozen: []Frozen{{Owner: "b", Since: b.Since.Format(time.RFC3339Nano), At: t0.Add(-RerunAfter), Class: "make test"}}, Short: true}
	h := &host{kill: 3, sig: critical()}
	st := Run(in, st0, h.apply)
	if len(st.Frozen) != 0 || len(st.RerunKills["make test"]) != 1 {
		t.Fatalf("state %+v", st)
	}
	for _, k := range []Kind{Kill, KeepKills, RerunWait, Raise, Release, HoldKilled} {
		if !slices.Contains(h.kinds(), k) {
			t.Fatalf("no %v in %v", k, h.kinds())
		}
	}
	if n := h.notices("b"); n[0]["killed"] != "make test" {
		t.Fatalf("notice %+v", n)
	}
	h = &host{kill: 0, sig: critical()}
	if st := Run(in, st0, h.apply); len(st.Frozen) != 1 || len(st.RerunKills) != 0 || slices.Contains(h.kinds(), Release) {
		t.Fatalf("a kill of nothing changed %+v", st)
	}
	// RerunCap kills in the hour: frozen instead.
	st0.RerunKills = map[string][]time.Time{"make test": {t0.Add(-3 * time.Minute), t0.Add(-2 * time.Minute), t0.Add(-time.Minute)}}
	h = &host{kill: 3, sig: critical()}
	if Run(in, st0, h.apply); slices.Contains(h.kinds(), Kill) {
		t.Fatal("a capped class was killed")
	}
}

// When memory recovers the gate's held commands are told to retry, in
// order, and the memory notice says nothing.
func TestTickRetriesTheGateOnRecovery(t *testing.T) {
	in := inputs(&fakeView{}, calm())
	h := &host{sig: calm(), gate: []string{"t1", "t2"}}
	in.GateHeld = 2
	st := Run(in, State{Short: true}, h.apply)
	if st.Short {
		t.Fatal("still short")
	}
	var told []string
	for _, d := range h.applied {
		if d.Kind == Notify && d.Args["retry"] == true {
			told = append(told, d.Thread)
		}
	}
	if !slices.Equal(told, []string{"t1"}) { // one at a time
		t.Fatalf("retry %v", told)
	}
}

// The memory notice tells the holder whose job grew most once per episode,
// from the signals and growth read after the freezes.
func TestTickMemoryNoticeOncePerEpisode(t *testing.T) {
	in := inputs(&fakeView{}, calm(), hold("a", time.Hour), hold("b", time.Minute))
	in.Can.Guard = false
	short := calm()
	short.Headroom = f(0.05)
	apply := func(d Decision) Answer {
		switch d.Kind {
		case ReadSignals:
			return Answer{Signals: short}
		case ReadGrowth:
			return Answer{Growth: map[string]uint64{"a": 1e9, "b": 2e9}}
		}
		return Answer{}
	}
	var told []Decision
	st := Run(in, State{}, func(d Decision) Answer {
		if d.Kind == NotifyMemory {
			told = append(told, d)
		}
		return apply(d)
	})
	if len(told) != 1 || told[0].Thread != "b" || told[0].Grew != 2e9 || !st.MemTold {
		t.Fatalf("told %+v", told)
	}
	told = nil
	Run(in, st, func(d Decision) Answer {
		if d.Kind == NotifyMemory {
			told = append(told, d)
		}
		return apply(d)
	})
	if len(told) != 0 {
		t.Fatal("told twice in one episode")
	}
}

// decision 0029 S2: memoryGuard requires meaningful
// growth (at least 100 MB / 0.1 GB, matching %.1f GB) before emitting
// NotifyMemory so Fyr never blames a job that grew 0.0 GB.
func TestTickMemoryNoticeIgnoresTinyGrowth(t *testing.T) {
	in := inputs(&fakeView{}, calm(), hold("a", time.Minute))
	in.Can.Guard = false
	short := calm()
	short.Headroom = f(0.05)

	var growth uint64 = 20_000_000 // 20 MB < 100 MB
	apply := func(d Decision) Answer {
		switch d.Kind {
		case ReadSignals:
			return Answer{Signals: short}
		case ReadGrowth:
			return Answer{Growth: map[string]uint64{"a": growth}}
		}
		return Answer{}
	}
	var told []Decision
	st := Run(in, State{}, func(d Decision) Answer {
		if d.Kind == NotifyMemory {
			told = append(told, d)
		}
		return apply(d)
	})
	if len(told) != 0 {
		t.Fatalf("notified on tiny 20 MB growth: %+v", told)
	}

	growth = 99_999_999 // still under 0.1 GB
	st = Run(in, st, func(d Decision) Answer {
		if d.Kind == NotifyMemory {
			told = append(told, d)
		}
		return apply(d)
	})
	if len(told) != 0 {
		t.Fatalf("notified under 100 MB threshold: %+v", told)
	}

	// Once the job grows to at least 100 MB (0.1 GB) in the same episode, it is told once.
	growth = 100_000_000
	st = Run(in, st, func(d Decision) Answer {
		if d.Kind == NotifyMemory {
			told = append(told, d)
		}
		return apply(d)
	})
	if len(told) != 1 || told[0].Thread != "a" || told[0].Grew != 100_000_000 || !st.MemTold {
		t.Fatalf("expected one NotifyMemory at 0.1 GB, got told=%+v memTold=%v", told, st.MemTold)
	}
}

// Tick never writes the state it is given.
func TestTickLeavesItsInputAlone(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"b": 3e9}}
	in := inputs(v, critical(), hold("a", time.Hour), hold("b", time.Minute))
	st := State{FrozeHolds: map[string]FrozeHold{}, UndFroze: map[string]UndFreeze{}}
	h := &host{ok: true, sig: critical()}
	Run(in, st, h.apply)
	if len(st.FrozeHolds) != 0 || len(st.Frozen) != 0 {
		t.Fatalf("the caller's state changed: %+v", st)
	}
}

// a thread thawed MaxThawsPerHour times within the hour
// is not frozen again until the oldest of those thaws is an hour old: each
// new hold of a job (a pre-push check run again and again) got its own
// freeze, so a 2 s stall spike froze and thawed one thread a fourth time
// (invariant freeze-cycling).
func TestTickDoesNotFreezeAThreadThawedOftenThisHour(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"a": 1e9, "c": 3e9}}
	in := inputs(v, critical(), hold("a", time.Hour), hold("c", time.Minute))
	thaws := []time.Time{t0.Add(-50 * time.Minute), t0.Add(-30 * time.Minute), t0.Add(-10 * time.Minute)}
	h := &host{ok: true, sig: critical()}
	st := Run(in, State{Thaws: map[string][]time.Time{"c": thaws}}, h.apply)
	if len(st.Frozen) != 0 || slices.Contains(h.kinds(), Freeze) {
		t.Fatalf("froze a thread thawed %d times this hour: %+v", len(thaws), st.Frozen)
	}
	// Two thaws in the hour leave room for one more freeze, and an old thaw does not count.
	h = &host{ok: true, sig: critical()}
	st = Run(in, State{Thaws: map[string][]time.Time{"c": {t0.Add(-2 * time.Hour), thaws[1], thaws[2]}}}, h.apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "c" {
		t.Fatalf("did not freeze with 2 thaws in the hour: %+v", st.Frozen)
	}
}

// A hold the guard froze and thawed is frozen again when memory stalls
// critically again.
func TestTickFreezesAThawedHoldAgain(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"a": 1e9, "c": 3e9}}
	in := inputs(v, critical(), hold("a", time.Hour), hold("c", time.Minute))
	since := t0.Add(-time.Minute)
	st0 := State{FrozeHolds: map[string]FrozeHold{"c": {Since: since, N: 1}}, Thaws: map[string][]time.Time{"c": {t0.Add(-30 * time.Second)}}}
	h := &host{ok: true, sig: critical()}
	st := Run(in, st0, h.apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "c" {
		t.Fatalf("did not freeze the thawed hold again: %+v", st.Frozen)
	}
	if fh := st.FrozeHolds["c"]; !fh.Since.Equal(since) || fh.N != 2 {
		t.Fatalf("FrozeHolds %+v, want the second freeze of the hold", fh)
	}
	if !slices.ContainsFunc(h.applied, func(d Decision) bool { return d.Kind == Log && strings.Contains(d.Msg, "freeze=2/3") }) {
		t.Fatalf("the log does not count the freeze: %+v", h.applied)
	}
}

// near oomd's limit the cap yields. oomd kills the whole
// thread, its agent with it, so a fourth freeze is the lesser cost; it is said
// in the log.
func TestTickFreezesAThreadThawedOftenNearOomd(t *testing.T) {
	v := &fakeView{growth: map[string]uint64{"a": 1e9, "c": 3e9}}
	sig := critical()
	sig.OomdLimit, sig.UnitStall = 85, f(78)
	in := inputs(v, sig, hold("a", time.Hour), hold("c", time.Minute))
	thaws := []time.Time{t0.Add(-50 * time.Minute), t0.Add(-30 * time.Minute), t0.Add(-10 * time.Minute)}
	h := &host{ok: true, sig: sig}
	st := Run(in, State{Thaws: map[string][]time.Time{"c": thaws}}, h.apply)
	if len(st.Frozen) != 1 || st.Frozen[0].Owner != "c" {
		t.Fatalf("near oomd's limit, did not freeze the thread thawed %d times: %+v", len(thaws), st.Frozen)
	}
	if !slices.ContainsFunc(h.applied, func(d Decision) bool { return d.Kind == Log && strings.Contains(d.Msg, "may be frozen again") }) {
		t.Fatalf("no log line for the cap that yields: %+v", h.applied)
	}
	// Below the margin the cap holds.
	sig.UnitStall = f(60)
	h = &host{ok: true, sig: sig}
	st = Run(inputs(v, sig, hold("a", time.Hour), hold("c", time.Minute)), State{Thaws: map[string][]time.Time{"c": thaws}}, h.apply)
	if len(st.Frozen) != 0 {
		t.Fatalf("froze a thread thawed %d times at 60 %% of oomd's 85 %%: %+v", len(thaws), st.Frozen)
	}
}

// Every thaw is counted against its thread, jobs and undeclared work alike.
func TestTickCountsEachThaw(t *testing.T) {
	v := &fakeView{}
	b := hold("b", time.Hour)
	in := inputs(v, calm(), hold("a", 2*time.Hour), b)
	st := State{Frozen: []Frozen{{Owner: "b", Since: b.Since.Format(time.RFC3339Nano), At: t0.Add(-FreezeMax)}}, Short: true}
	st = Run(in, st, (&host{sig: calm()}).apply)
	if got := st.Thaws["b"]; len(got) != 1 || !got[0].Equal(t0) {
		t.Fatalf("thaws %+v", st.Thaws)
	}
}

// when memory recovers the gate's held threads
// are released one at a time, the next GateSettle after the one before ran,
// or GateRerunWait after its release when it did not run; none while memory
// is short or on a tick that thawed work.
func TestTickReleasesTheGateOneThreadAtATime(t *testing.T) {
	h := &host{sig: calm(), gate: []string{"a", "b", "c", "d"}}
	tickAt := func(st State, at time.Time, ran time.Time, sig resource.Signals) (State, []string) {
		in := inputs(&fakeView{}, sig)
		in.Now, in.GateHeld, in.GateRan = at, len(h.gate), ran
		n := len(h.applied)
		st = Run(in, st, h.apply)
		var told []string
		for _, d := range h.applied[n:] {
			if d.Kind == Notify && d.Args["retry"] == true {
				told = append(told, d.Thread)
			}
		}
		return st, told
	}
	st := State{Short: true}
	st, told := tickAt(st, t0, time.Time{}, critical())
	if len(told) != 0 {
		t.Fatalf("released while memory is short: %v", told)
	}
	st, told = tickAt(st, t0.Add(10*time.Second), time.Time{}, calm())
	if !reflect.DeepEqual(told, []string{"a"}) {
		t.Fatalf("first tick after the recovery released %v, want [a]", told)
	}
	ran := t0.Add(15 * time.Second)
	st, told = tickAt(st, t0.Add(20*time.Second), ran, calm())
	if len(told) != 0 {
		t.Fatalf("released %v before a's run settled", told)
	}
	st, told = tickAt(st, ran.Add(GateSettle), ran, calm())
	if !reflect.DeepEqual(told, []string{"b"}) {
		t.Fatalf("after a's run settled released %v, want [b]", told)
	}
	// b never runs its command again: c goes GateRerunWait after b's release.
	rel := ran.Add(GateSettle)
	st, told = tickAt(st, rel.Add(GateRerunWait-time.Second), ran, calm())
	if len(told) != 0 {
		t.Fatalf("released %v before b's wait ran out", told)
	}
	frozen := st
	frozen.Frozen = []Frozen{{Owner: "x", At: rel.Add(GateRerunWait - FreezeMax), Since: t0.Format(time.RFC3339Nano)}}
	if _, told = tickAt(frozen, rel.Add(GateRerunWait), ran, calm()); len(told) != 0 {
		t.Fatalf("released %v on the tick frozen work thawed", told)
	}
	st, told = tickAt(st, rel.Add(GateRerunWait), ran, calm())
	if !reflect.DeepEqual(told, []string{"c"}) {
		t.Fatalf("after b's wait released %v, want [c]", told)
	}
	h.gate = nil
	if st, _ = tickAt(st, rel.Add(time.Hour), ran, calm()); !st.GateReleased.IsZero() {
		t.Fatalf("the release clock outlived the hold: %v", st.GateReleased)
	}
}

// the next held command is released only when the
// memory free above the reserve fits what it is predicted to take; a command
// bigger than all the room still goes when nothing else runs.
func TestReleaseGateWaitsForRoom(t *testing.T) {
	release := func(headroom float64, next uint64, held ...resource.Holder) []string {
		sig := calm()
		sig.Headroom = f(headroom)
		h := &host{sig: sig, gate: []string{"w"}}
		in := inputs(&fakeView{}, sig, held...)
		in.GateHeld, in.GateNext = 1, next
		Run(in, State{}, h.apply)
		var told []string
		for _, d := range h.applied {
			if d.Kind == Notify && d.Args["retry"] == true {
				told = append(told, d.Thread)
			}
		}
		return told
	}
	busy := hold("a", time.Hour)
	// 1 Dec: 23 % of 16 GB free is 2.1 GB above the 10 % reserve; a 3 GB run waits.
	if told := release(0.23, 3e9, busy); len(told) != 0 {
		t.Fatalf("released a 3 GB command into 2.1 GB of room: %v", told)
	}
	if told := release(0.35, 3e9, busy); !slices.Equal(told, []string{"w"}) {
		t.Fatalf("3.6 GB of room did not release a 3 GB command: %v", told)
	}
	// Bigger than the room can ever be: it waits for all of it.
	if told := release(0.8, 20e9, busy); len(told) != 0 {
		t.Fatalf("released a 20 GB command beside running work: %v", told)
	}
	if told := release(1, 20e9, busy); !slices.Equal(told, []string{"w"}) {
		t.Fatalf("all the room free did not release a 20 GB command: %v", told)
	}
	// Nothing heavy runs: it goes on the old test.
	if told := release(0.2, 3e9); !slices.Equal(told, []string{"w"}) {
		t.Fatalf("held with nothing running: %v", told)
	}
	// No prediction: the old test.
	if told := release(0.2, 0, busy); !slices.Equal(told, []string{"w"}) {
		t.Fatalf("held with no prediction: %v", told)
	}
}
