package engine

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/quota"
	"github.com/meros/fyr/internal/slots"
	"github.com/meros/fyr/internal/store"
)

// restartEngine closes st and opens the same database in a new engine, as a
// fyrd restart does.
func restartEngine(t *testing.T, dir string, st *store.Store) (*Engine, *store.Store) {
	t.Helper()
	st.Close()
	st2, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st2.Close() })
	e := New(st2)
	if err := e.Load(); err != nil {
		t.Fatal(err)
	}
	return e, st2
}

func openEngine(t *testing.T) (*Engine, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	e := New(st)
	if err := e.Load(); err != nil {
		t.Fatal(err)
	}
	return e, st, dir
}

// the runaway limits of thread_new and
// thread_send are not reset by a restart.
func TestThreadToolLimitsSurviveRestart(t *testing.T) {
	t.Parallel()
	e, st, dir := openEngine(t)
	now := time.Now()
	for i := 0; i < 12; i++ {
		if !e.newLimit.allow("t_a", now) {
			t.Fatalf("new %d refused", i)
		}
	}
	for i := 0; i < 10; i++ {
		if !e.sendLimit.allow("t_a", now) {
			t.Fatalf("send %d refused", i)
		}
	}
	e2, _ := restartEngine(t, dir, st)
	if e2.newLimit.allow("t_a", now.Add(time.Minute)) {
		t.Error("thread_new limit reset by a restart")
	}
	if e2.sendLimit.allow("t_a", now.Add(time.Minute)) {
		t.Error("thread_send limit reset by a restart")
	}
	if !e2.sendLimit.allow("t_a", now.Add(5*time.Minute+time.Second)) || !e2.sendLimit.allow("t_b", now) {
		t.Error("5 minutes later, or another thread, is still refused")
	}
	if !e2.newLimit.allow("t_a", now.Add(time.Hour+time.Second)) || !e2.newLimit.allow("t_b", now) {
		t.Error("an hour later, or another thread, is still refused")
	}
}

// an exhausted quota window's reset time and the
// resets already announced survive a restart, so the wake at the reset is
// neither lost nor sent twice.
func TestQuotaResetsSurviveRestart(t *testing.T) {
	t.Parallel()
	e, st, dir := openEngine(t)
	now := time.Now().UTC().Truncate(time.Second)
	reset := now.Add(2 * time.Hour)
	e.mu.Lock()
	e.recordExhaustedQuotaLocked([]quota.Status{{Profile: "claude", Windows: []quota.Window{{Name: "5 h", UsedPct: 100, ResetsAt: &reset}}}}, now)
	e.quotaResetSent["t_a\x00claude\x005 h"] = now.Add(-time.Hour)
	e.saveQuotaResetsLocked(now)
	e.mu.Unlock()

	e2, st2 := restartEngine(t, dir, st)
	if got := e2.quotaWindows["claude\x005 h"]; !got.Equal(reset) {
		t.Fatalf("reset time after restart %v", got)
	}
	if got := e2.quotaResetSent["t_a\x00claude\x005 h"]; !got.Equal(now.Add(-time.Hour)) {
		t.Fatalf("sent mark after restart %v", got)
	}
	// Due: the window leaves the store with the next save.
	e2.mu.Lock()
	e2.dueQuotaResetsLocked(reset.Add(time.Second))
	e2.mu.Unlock()
	e3, _ := restartEngine(t, dir, st2)
	if _, ok := e3.quotaWindows["claude\x005 h"]; ok {
		t.Fatal("a reset that fired came back after a restart")
	}
}

// the rerun cap (decision 0036 (F)) counts kills
// from before a restart.
func TestRerunKillsSurviveRestart(t *testing.T) {
	t.Parallel()
	e, st, dir := openEngine(t)
	now := time.Now()
	e.mu.Lock()
	e.Guard.gs.RerunKills = map[string][]time.Time{"make test": {now.Add(-time.Minute), now}, "old": {now.Add(-guard.RerunCapFor - time.Minute)}}
	e.keepRerunKills(e.Guard.gs.RerunKills)
	e.mu.Unlock()
	e2, st2 := restartEngine(t, dir, st)
	e2.UseSlots(slots.Open(2, st2)) // as fyrd wires it, after Load
	if got := e2.Guard.gs.RerunKills["make test"]; len(got) != 2 {
		t.Fatalf("kills after restart %v", got)
	}
	if _, ok := e2.Guard.gs.RerunKills["old"]; ok {
		t.Fatal("kills older than RerunCapFor came back")
	}
}

// a hold told once that its job is heavier than predicted
// (decision 0029 S3) is not told again after a restart; a new hold is.
func TestSlotOverToldSurvivesRestart(t *testing.T) {
	t.Parallel()
	told := 0
	over := func(string) (string, float64, float64, bool) { told++; return "build", 40, 20, true }
	e, st, dir := openEngine(t)
	e.UseSlots(slots.Open(2, st))
	e.SlotOver = over
	since := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	snap := resource.Snapshot{Held: []resource.Holder{{Owner: "t_a", Since: since}}}
	e.heavierThanPredicted(snap)
	if told != 1 {
		t.Fatalf("told %d times, want 1", told)
	}
	e2, st2 := restartEngine(t, dir, st)
	e2.UseSlots(slots.Open(2, st2))
	e2.SlotOver = over
	e2.heavierThanPredicted(snap)
	if told != 1 {
		t.Fatalf("the same hold was told again after a restart (%d)", told)
	}
	e2.heavierThanPredicted(resource.Snapshot{Held: []resource.Holder{{Owner: "t_a", Since: since.Add(time.Minute)}}})
	if told != 2 {
		t.Fatalf("a new hold was not told (%d)", told)
	}
}

// a killed job's rerun wait survives a fyrd restart
// (including UseSlots after Load), keeps the rerun on the full admission path
// instead of bypassing as a learned soft class, and is cleared from KV once
// the rerun is admitted, cancelled, or its thread settles.
func TestRerunWaitSurvivesRestart(t *testing.T) {
	t.Parallel()
	e, st, dir := openEngine(t)
	now := time.Now().UTC().Truncate(time.Second)
	e.SetNow(func() time.Time { return readClock(&now) })
	p := slots.Open(3, st)
	e.UseSlots(p)
	th := runningThreads(t, e, 3)
	a, b, c := th[0], th[1], th[2]
	free := 0.5
	cgroupSignals(e, &free)
	e.SlotGrowth = func(string) uint64 { return 0 }
	mech(e).freeze = func(string) bool { return true }
	mech(e).thaw = func(string) {}
	r := useRerun(t, e, "make test")
	r.wall = 3 * time.Minute
	if got := e.HeavyGate(HeavyCall{Thread: a, Class: "go test ./...", ToolUse: "a1"}); got != "" {
		t.Fatal(got)
	}
	setClock(&now, now.Add(time.Minute))
	if got := e.HeavyGate(HeavyCall{Thread: b, Class: "make test", ToolUse: "b1"}); got != "" {
		t.Fatal(got)
	}
	setClock(&now, now.Add(time.Minute))
	if got := e.HeavyGate(HeavyCall{Thread: c, Class: "make test", ToolUse: "c1"}); got != "" {
		t.Fatal(got)
	}
	free = 0.04
	e.Tick() // kills c (newest)
	setClock(&now, now.Add(time.Second))
	e.Tick() // kills b (next newest)
	if !e.RerunWaiting(b) || !e.RerunWaiting(c) {
		t.Fatalf("setup: waiting b=%t c=%t", e.RerunWaiting(b), e.RerunWaiting(c))
	}

	// Cancel c before restart: its rerun wait must not return after restart.
	if err := e.HeavyCancel(c); err != nil {
		t.Fatalf("cancel c: %v", err)
	}

	// Restart fyrd: Load then UseSlots, as fyrd wires it.
	e2, st2 := restartEngine(t, dir, st)
	if !e2.RerunWaiting(b) {
		t.Fatal("b lost its rerunWait across Load")
	}
	if e2.RerunWaiting(c) {
		t.Fatal("cancelled rerunWait c came back after restart")
	}
	p2 := slots.Open(3, st2)
	e2.UseSlots(p2)
	if !e2.RerunWaiting(b) {
		t.Fatal("UseSlots wiped b's rerunWait after Load")
	}

	// With memory short after restart, b's rerun is still queued even when its
	// class is learned/soft (never bypasses admission).
	short := true
	p2.Admit = func(resource.Holder, []resource.Holder) (bool, string, string) {
		if short {
			return false, "memory short", resource.ResMem
		}
		return true, "", ""
	}
	e2.HeavySoft = func(string) bool { return true }
	if got := e2.HeavyGate(HeavyCall{Thread: b, Class: "make test", ToolUse: "b2"}); !strings.Contains(got, "queued") {
		t.Fatalf("b's rerun bypassed admission after restart: %q", got)
	}

	// Once memory recovers and b's rerun is admitted, rerunWait is consumed
	// and removed from KV so another restart does not revive it.
	short = false
	p2.Fill()
	if got := e2.HeavyGate(HeavyCall{Thread: b, Class: "make test", ToolUse: "b3"}); got != "" || e2.RerunWaiting(b) {
		t.Fatalf("admitted rerun: got=%q waiting=%t", got, e2.RerunWaiting(b))
	}
	e3, st3 := restartEngine(t, dir, st2)
	e3.UseSlots(slots.Open(3, st3))
	if e3.RerunWaiting(b) {
		t.Fatal("consumed rerunWait b came back after restart")
	}

	// Settling a thread clears its persisted rerunWait so it does not linger.
	e3.applyGuard(guard.Decision{Kind: guard.RerunWait, Thread: a, Entry: "make test"}, now)
	if !e3.RerunWaiting(a) {
		t.Fatal("a not marked rerun waiting")
	}
	if rep := e3.Command(api.Cmd{CommandID: "settle-a", Action: "thread.settle", ThreadID: a, Args: core.Args{"now": true}}); !rep.OK {
		t.Fatalf("settle a: %+v", rep)
	}
	if e3.RerunWaiting(a) {
		t.Fatal("settled thread a still has rerunWait in memory")
	}
	e4, st4 := restartEngine(t, dir, st3)
	e4.UseSlots(slots.Open(3, st4))
	if e4.RerunWaiting(a) {
		t.Fatal("settled thread a's rerunWait came back after restart")
	}
}
