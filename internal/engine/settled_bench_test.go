package engine

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/store"
)

// manyThreads is an engine with settled threads, each with two PRs that
// landed and a reference to a host record, and live ones with open PRs, as
// a host after months of use (V0.settled-lock-cost).
func manyThreads(tb testing.TB, settled, live int) *Engine {
	tb.Helper()
	SerialCheckEveryApply = false
	tb.Cleanup(func() { SerialCheckEveryApply = true })
	st, err := store.Open(filepath.Join(tb.TempDir(), "fyr.db"))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { st.Close() })
	e := New(st)
	if err := e.Load(); err != nil {
		tb.Fatal(err)
	}
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	e.Now = func() time.Time { return now }
	cwd := tb.TempDir()
	n := 0
	mk := func(settle bool) {
		n++
		r := e.Command(api.Cmd{CommandID: fmt.Sprintf("c%d", n), Action: "thread.create", Args: core.Args{"cwd": cwd, "text": "hi"}})
		if !r.OK {
			tb.Fatalf("create: %+v", r)
		}
		id := r.ThreadID
		for i := 1; i <= 2; i++ {
			u := fmt.Sprintf("https://github.com/acme/app/pull/%d", n*10+i)
			state := core.PRState("OPEN")
			if settle {
				state = "MERGED"
			}
			if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsGitHub), Kind: core.KindPRObserved, Thread: id, Args: core.PR{URL: u, Repo: "acme/app", Number: n*10 + i, State: state, Checks: core.ChecksPass, Head: fmt.Sprintf("h%d", i), Title: "Fix", CheckedAt: &now}}); err != nil {
				tb.Fatal(err)
			}
		}
		if settle {
			if r := e.Command(api.Cmd{CommandID: fmt.Sprintf("s%d", n), Action: "thread.settle", ThreadID: id}); !r.OK {
				tb.Fatalf("settle: %+v", r)
			}
		}
		// A reference to a host record of its own and to one shared by ten
		// threads, as the change view gives them.
		e.mu.Lock()
		t := core.CloneThread(e.threads[id])
		for _, rid := range []string{fmt.Sprintf("r%d", n), fmt.Sprintf("shared%d", n/10)} {
			if e.records[rid] == nil {
				e.records[rid] = &core.Change{ID: rid, Kind: "code", Branch: "b-" + rid, Phase: core.PhaseWorking, UpdatedAt: now}
			}
			t.Refs = append(t.Refs, core.Ref{ID: rid, Repo: "acme/app", Branch: "b-" + rid})
		}
		e.putThread(t)
		e.mu.Unlock()
	}
	for i := 0; i < settled; i++ {
		mk(true)
	}
	for i := 0; i < live; i++ {
		mk(false)
	}
	return e
}

// V0.settled-lock-cost: the readers that need no DTO (the GitHub poller's
// lists, the self-deploy pass) and the tick build none for a settled thread;
// only the threads that changed are built.
func TestSettledThreadsBuildNoDTO(t *testing.T) {
	e := manyThreads(t, 200, 3)
	e.Tick() // the first tick sends what changed since the load
	e.builds.Store(0)
	w := PRWatch{E: e}
	e.Tick()
	if len(w.Snapshot()) == 0 {
		t.Fatal("the live threads' open PRs are not watched")
	}
	w.Issues()
	w.Deploys()
	e.SelfDeployed("acme/app", "build-1", func(string) bool { return false })
	if n := e.builds.Load(); n != 0 {
		t.Fatalf("built %d DTOs for threads that did not change", n)
	}
	// change_list's project scope builds the project's threads only.
	if got := e.SnapshotWhere(func(x *core.Thread) bool { return x.Settle.At == nil }); len(got) != 3 {
		t.Fatalf("SnapshotWhere = %d threads, want the 3 live ones", len(got))
	}
	if n := e.builds.Load(); n != 3 {
		t.Fatalf("SnapshotWhere built %d DTOs, want 3", n)
	}
}

// V0.settled-lock-cost: a DTO holds the thread's record, not a JSON clone
// made under the lock: a record is never changed in place.
func TestSnapshotHoldsTheRecord(t *testing.T) {
	e := manyThreads(t, 3, 2)
	for _, d := range e.Snapshot() {
		e.mu.Lock()
		rec := e.threads[d.ID]
		e.mu.Unlock()
		if d.Thread != rec {
			t.Fatalf("thread %s: the snapshot holds a copy of its record", d.ID)
		}
	}
	id := e.Snapshot()[0].ID
	before := e.ThreadsByID([]string{id})[0].Thread
	snap := core.CloneThread(before)
	if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindDigest, Thread: id, Args: core.DigestArgs{Summary: "next"}}); err != nil {
		t.Fatal(err)
	}
	if after := e.ThreadsByID([]string{id})[0].Thread; after == before || after.Summary != "next" {
		t.Fatalf("the apply did not put a new record in place")
	}
	if !slices.Equal(mustJSON(t, before), mustJSON(t, snap)) {
		t.Fatal("the apply changed the record a reader held")
	}
}

// V0.settled-lock-cost: referencing reads an index that follows every
// change of a thread's references, its archive and its removal.
func TestReferencingFollowsRefs(t *testing.T) {
	e := manyThreads(t, 25, 2)
	brute := func(id string) []string {
		var ids []string
		for tid, x := range e.threads {
			if x.ArchivedAt == nil && slices.ContainsFunc(x.Refs, func(r core.Ref) bool { return r.ID == id }) {
				ids = append(ids, tid)
			}
		}
		sort.Strings(ids)
		return ids
	}
	check := func(step string) {
		t.Helper()
		e.mu.Lock()
		defer e.mu.Unlock()
		for rid := range e.records {
			if got, want := e.referencing(rid), brute(rid); !slices.Equal(got, want) {
				t.Fatalf("%s: referencing(%s) = %v, want %v", step, rid, got, want)
			}
		}
	}
	check("load")
	e.mu.Lock()
	var ids []string
	for id := range e.threads {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	a := core.CloneThread(e.threads[ids[0]])
	a.Refs = append(a.Refs, core.Ref{ID: "shared1"})
	e.putThread(a)
	e.mu.Unlock()
	check("a new reference")
	e.mu.Lock()
	b := core.CloneThread(e.threads[ids[1]])
	b.Refs = nil
	e.putThread(b)
	e.mu.Unlock()
	check("references dropped")
	if r := e.Command(api.Cmd{CommandID: "arch", Action: "thread.archive", ThreadID: ids[2]}); !r.OK {
		t.Fatalf("archive: %+v", r)
	}
	check("archived")
	e.rollbackHandIn(ids[3])
	check("removed")
}

func mustJSON(t *testing.T, x *core.Thread) []byte {
	t.Helper()
	b, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// V0.settled-overdue-cost: the tick check reads a settled thread's own rules
// again once its record changes or a clock of its rules is reached, and
// only then: a rule that holds is still reported.
func TestOverdueCheckFollowsTheRecord(t *testing.T) {
	e := manyThreads(t, 3, 0)
	out := invLog(t, e)
	now := e.Now()
	e.Tick()
	e.checkThreadTick(now)
	var id string
	e.mu.Lock()
	for tid, x := range e.threads {
		if len(x.Changes) > 0 && core.FindRule(x, "builtins:"+x.Changes[0].ID) != nil {
			id = tid
		}
	}
	if id == "" {
		e.mu.Unlock()
		t.Fatal("no settled thread with a builtins rule")
	}
	if n := len(e.inv.overdueOK); n != 3 {
		e.mu.Unlock()
		t.Fatalf("%d threads remembered clean, want 3", n)
	}
	// A new record whose change moved without the rule firing.
	x := core.CloneThread(e.threads[id])
	x.Changes[0].Title = "moved"
	e.putThread(x)
	e.mu.Unlock()
	e.checkThreadTick(now)
	if n := invLines(out, InvThreadRuleOverdue); n != 1 {
		t.Fatalf("a moved change on a new record: want 1 %s, got %d:\n%s", InvThreadRuleOverdue, n, out)
	}

	// A clock: clean before it, reported once it is reached.
	e.mu.Lock()
	var other string
	for tid := range e.threads {
		if tid != id {
			other = tid
		}
	}
	at := now.Add(time.Hour)
	y := core.CloneThread(e.threads[other])
	y.Rules = append(y.Rules, core.Rule{ID: "w_clock", Purpose: core.PurposeWatch, When: core.When{Kind: core.WhenAt, At: &at},
		Then: core.Then{Kind: core.KindRuleNotify}, After: core.AfterDisarm, Status: core.RuleArmed})
	e.putThread(y)
	e.mu.Unlock()
	e.checkThreadTick(now)
	if m := e.inv.overdueOK[other]; !m.until.Equal(at) {
		t.Fatalf("remembered until %v, want the clock %v", m.until, at)
	}
	e.checkThreadTick(at)
	if !strings.Contains(out.String(), "w_clock") {
		t.Fatalf("the reached clock is not reported:\n%s", out)
	}
}

// lockHolds records the mean hold of e.mu per locking function.
type lockHolds struct {
	mu  sync.Mutex
	sum map[string]time.Duration
	n   map[string]int
}

func watchHolds(e *Engine) *lockHolds {
	h := &lockHolds{sum: map[string]time.Duration{}, n: map[string]int{}}
	e.mu.Held = func(pc uintptr, d time.Duration) {
		name := "?"
		if f := runtime.FuncForPC(pc); f != nil {
			name = f.Name()
			if i := strings.LastIndex(name, "."); i >= 0 {
				name = name[i+1:]
			}
		}
		h.mu.Lock()
		h.sum[name] += d
		h.n[name]++
		h.mu.Unlock()
	}
	return h
}

func (h *lockHolds) get(name string) time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.n[name] == 0 {
		return 0
	}
	return h.sum[name] / time.Duration(h.n[name])
}

// BenchmarkSettledLockHold is how long, on the mean, Tick, Snapshot, the
// poller's list and an apply hold e.mu on a host with 2,000 settled threads
// and 30 live ones, against one with the live ones alone
// (V0.settled-lock-cost). Its budget, per settled thread: 20 µs more for a
// Snapshot, which builds every thread as it returns them all, and 2 µs more
// for Tick, the poller's list and an apply, which only walk the records
// (before the fix: 60 µs and more, a JSON clone of every thread). Wall time
// is no gate on a loaded runner, so make test does not run it:
// go test -run X -bench SettledLockHold ./internal/engine.
func BenchmarkSettledLockHold(b *testing.B) {
	const settled = 2000
	type row struct{ tick, snap, watch, apply time.Duration }
	measure := func(settled int) row {
		e := manyThreads(b, settled, 30)
		e.Tick()
		h := watchHolds(e)
		w := PRWatch{E: e}
		live := ""
		for _, t := range e.liveThreads() {
			if t.Settle.At == nil {
				live = t.ID
			}
		}
		for i := 0; i < b.N; i++ {
			e.Tick()
			e.Snapshot()
			w.Snapshot()
			if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindDigest, Thread: live, Args: core.DigestArgs{Summary: fmt.Sprintf("step %d", i)}}); err != nil {
				b.Fatal(err)
			}
		}
		return row{h.get("Tick"), h.get("SnapshotWhere"), h.get("liveThreads"), h.get("apply")}
	}
	base := measure(0)
	many := measure(settled)
	b.ReportMetric(float64(many.tick.Microseconds()), "tick-µs")
	b.ReportMetric(float64(many.snap.Microseconds()), "snapshot-µs")
	b.ReportMetric(float64(many.watch.Microseconds()), "poller-µs")
	b.ReportMetric(float64(many.apply.Microseconds()), "apply-µs")
	for _, c := range []struct {
		name       string
		base, many time.Duration
		per        time.Duration
	}{
		{"Snapshot", base.snap, many.snap, 20 * time.Microsecond},
		{"Tick", base.tick, many.tick, 2 * time.Microsecond},
		{"the poller's list", base.watch, many.watch, 2 * time.Microsecond},
		{"an apply", base.apply, many.apply, 2 * time.Microsecond},
	} {
		if per := (c.many - c.base) / settled; per > c.per {
			b.Errorf("%s holds the lock %v more per settled thread (%v against %v), budget %v", c.name, per, c.many, c.base, c.per)
		}
	}
}

// BenchmarkSettledTickCheck is the CPU of the thread invariants' tick check
// on a host with 2,000 settled threads and 30 live ones, against one with
// the live ones alone (V0.settled-overdue-cost). A settled thread whose
// record did not change costs no rule evaluation; its budget is 1 µs per
// settled thread (before the fix: about 6 µs, a JSON digest of each change
// a builtins rule watches). Wall time is no gate on a loaded runner, so make
// test does not run it: go test -run X -bench SettledTickCheck ./internal/engine.
func BenchmarkSettledTickCheck(b *testing.B) {
	const settled = 2000
	measure := func(settled int) time.Duration {
		e := manyThreads(b, settled, 30)
		e.Tick()
		e.checkThreadTick(e.Now())
		start := time.Now()
		for i := 0; i < b.N; i++ {
			e.checkThreadTick(e.Now())
		}
		return time.Since(start) / time.Duration(b.N)
	}
	base := measure(0)
	many := measure(settled)
	b.ReportMetric(float64(many.Microseconds()), "check-µs")
	if per := (many - base) / settled; per > time.Microsecond {
		b.Errorf("the tick check costs %v more per settled thread (%v against %v), budget 1µs", per, many, base)
	}
}
