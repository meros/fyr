package engine

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
	"github.com/meros/fyr/internal/guard/resource"
)

// fakeSleepJobs is the host's freezer for the sleep hold.
type fakeSleepJobs struct {
	mu     sync.Mutex
	start  []cgroup.SleepLeaf
	held   []cgroup.SleepLeaf
	thawed []string
	ended  int
	kept   [][]string // what SleepRecord kept, each time
}

func (f *fakeSleepJobs) FreezeForSleep() []cgroup.SleepLeaf {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.held = slices.Clone(f.start)
	return slices.Clone(f.held)
}
func (f *fakeSleepJobs) SleepLeaves() []cgroup.SleepLeaf {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.held)
}
func (f *fakeSleepJobs) ThawForSleep(dir string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.held = slices.DeleteFunc(f.held, func(l cgroup.SleepLeaf) bool { return l.Dir == dir })
	f.thawed = append(f.thawed, dir)
	return true
}
func (f *fakeSleepJobs) EndSleep() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ended++
	n := len(f.held)
	f.held = nil
	return n
}
func (f *fakeSleepJobs) record(dirs []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kept = append(f.kept, dirs)
}
func (f *fakeSleepJobs) thaws() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.thawed)
}

func sleepHarness(t *testing.T) (*harness, *fakeClock, *fakeSleepJobs, string, string) {
	t.Helper()
	h := newHarness(t, time.Minute)
	a := h.create("first")
	b := h.create("second")
	h.wait(a, "done", state(core.Done))
	h.wait(b, "done", state(core.Done))
	clk := &fakeClock{now: time.Date(2026, 12, 30, 22, 0, 0, 0, time.Local)}
	h.e.SetNow(clk.Now)
	jobs := &fakeSleepJobs{start: []cgroup.SleepLeaf{{Thread: a, Dir: "/cg/a/job"}, {Thread: b, Dir: "/cg/b/undeclared"}}}
	h.e.Sleep.Deps = SleepDeps{SleepJobs: jobs, SleepRecord: jobs.record}
	busy, free := 0.05, 0.8
	calm := true
	var mu sync.Mutex
	mech(h.e).sample = func() resource.Signals {
		mu.Lock()
		defer mu.Unlock()
		if !calm {
			b := 0.9
			return resource.Signals{HostBusy: &b, Headroom: &free}
		}
		return resource.Signals{HostBusy: &busy, Headroom: &free}
	}
	return h, clk, jobs, a, b
}

func frozenWhy(why string) func(core.Thread, core.Attention) bool {
	return func(t core.Thread, _ core.Attention) bool { return t.Frozen != nil && t.Frozen.Why == why }
}

// The whole hold: freeze before the sleep, wait locked after the wake, go on
// a calm minute after the unlock, one job at a time, and tell each agent
// when its work stood still.
func TestSleepHoldWaitsForTheUnlockThenOneByOne(t *testing.T) {
	t.Parallel()
	h, clk, jobs, a, b := sleepHarness(t)

	h.e.Sleep.Prepare()
	if h.e.Sleep.HoldWhy() == "" {
		t.Fatal("new heavy jobs may start while the host sleeps")
	}
	h.wait(a, "asleep row", frozenWhy(core.SleepWhyAsleep))
	h.wait(b, "asleep row", frozenWhy(core.SleepWhyAsleep))
	if st := h.e.Sleep.State(); st.Phase != "asleep" || st.Jobs != 2 || st.Wait != "sleep" {
		t.Fatalf("state %+v", st)
	}
	jobs.mu.Lock()
	if len(jobs.kept) == 0 || len(jobs.kept[0]) != 2 {
		t.Fatalf("the launcher's record: %v", jobs.kept)
	}
	jobs.mu.Unlock()

	clk.add(10 * time.Hour)
	h.e.Sleep.Lock(true, true)
	h.e.Sleep.Resumed()
	h.wait(a, "waking row", frozenWhy(core.SleepWhyWaking))
	if st := h.e.Sleep.State(); st.Phase != "waking" || st.Wait != "unlock" || st.Until == nil {
		t.Fatalf("state %+v", st)
	}
	if got := core.FrozenText(&core.Frozen{Why: core.SleepWhyWaking}); got != "Waits while the computer wakes up" {
		t.Fatalf("row text %q", got)
	}
	step := func(d time.Duration) {
		for end := clk.Now().Add(d); clk.Now().Before(end); {
			clk.add(10 * time.Second)
			h.e.Sleep.tick()
		}
	}
	step(3 * time.Minute)
	if n := len(jobs.thaws()); n != 0 {
		t.Fatalf("thawed %d while the session was locked", n)
	}
	h.e.Sleep.Lock(false, true)
	step(60 * time.Second) // the first tick after the unlock sees it
	if n := len(jobs.thaws()); n != 0 {
		t.Fatal("thawed before a calm minute after the unlock")
	}
	step(10 * time.Second)
	if got := jobs.thaws(); len(got) != 1 || got[0] != "/cg/a/job" {
		t.Fatalf("thaws %v a minute after the unlock, want t_a's job alone", got)
	}
	h.wait(a, "t_a runs again", func(t core.Thread, _ core.Attention) bool { return t.Frozen == nil })
	if !hasEvent(h.events(a), "slot", "stood") {
		t.Fatal("t_a's agent was not told when its work stood still")
	}
	if h.e.Sleep.HoldWhy() == "" {
		t.Fatal("new jobs may start before the release ended")
	}
	step(10 * time.Second)
	if n := len(jobs.thaws()); n != 1 {
		t.Fatal("the second job thawed with the first")
	}
	step(10 * time.Second)
	if got := jobs.thaws(); len(got) != 2 {
		t.Fatalf("thaws %v, want the second 20 s after the first", got)
	}
	h.wait(b, "t_b runs again", func(t core.Thread, _ core.Attention) bool { return t.Frozen == nil })
	if h.e.Sleep.HoldWhy() != "" || h.e.Sleep.State().Phase != "" {
		t.Fatalf("the hold did not end: why %q state %+v", h.e.Sleep.HoldWhy(), h.e.Sleep.State())
	}
	jobs.mu.Lock()
	last := jobs.kept[len(jobs.kept)-1]
	jobs.mu.Unlock()
	if len(last) != 0 {
		t.Fatalf("the launcher's record outlived the hold: %v", last)
	}
	// the agent's line names the stand-still.
	if txt := core.StoodText(time.Date(2026, 12, 30, 22, 0, 0, 0, time.Local), time.Date(2026, 12, 31, 8, 4, 0, 0, time.Local)); txt == "" ||
		!strings.Contains(txt, "from 30 Dec 22:00 to 31 Dec 08:04") {
		t.Fatalf("stood text %q", txt)
	}
}

// The owner's Go on thaws everything at once, before the unlock.
func TestSleepHoldGoOn(t *testing.T) {
	t.Parallel()
	h, clk, jobs, a, _ := sleepHarness(t)
	h.e.Sleep.Prepare()
	clk.add(time.Hour)
	h.e.Sleep.Lock(true, true)
	h.e.Sleep.Resumed()
	h.wait(a, "waking row", frozenWhy(core.SleepWhyWaking))
	if r := h.cmd(hostkinds.KindWakeGoOn, "", core.Args{}); !r.OK {
		t.Fatalf("go on: %+v", r)
	}
	if got := jobs.thaws(); len(got) != 2 {
		t.Fatalf("go on thawed %v, want both", got)
	}
	if h.e.Sleep.State().Phase != "" || h.e.Sleep.HoldWhy() != "" {
		t.Fatalf("hold after go on: %+v", h.e.Sleep.State())
	}
	h.wait(a, "runs again", func(t core.Thread, _ core.Attention) bool { return t.Frozen == nil })
}

// Nobody unlocks: the work goes on 10 min after the wake.
func TestSleepHoldGoesOnWhenNobodyUnlocks(t *testing.T) {
	t.Parallel()
	h, clk, jobs, _, _ := sleepHarness(t)
	h.e.Sleep.Prepare()
	clk.add(time.Hour)
	h.e.Sleep.Lock(true, true)
	h.e.Sleep.Resumed()
	for i := 0; i < 59; i++ {
		clk.add(10 * time.Second)
		h.e.Sleep.tick()
	}
	if len(jobs.thaws()) != 0 {
		t.Fatal("thawed before 10 min although locked")
	}
	clk.add(10 * time.Second)
	h.e.Sleep.tick()
	if len(jobs.thaws()) != 1 {
		t.Fatalf("thaws %v at 10 min after the wake, want one", jobs.thaws())
	}
}

// A start ends the sleep records the last fyrd left (its work was thawed).
func TestLeftSleepRecordsEndAtStart(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	a := h.create("first")
	h.wait(a, "done", state(core.Done))
	if _, err := h.e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindFrozen, Thread: a, Args: core.FrozenArgs{Key: core.SleepKey, Why: core.SleepWhyWaking}}); err != nil {
		t.Fatal(err)
	}
	h.e.Sleep.EndLeftRecords()
	h.wait(a, "record ended", func(t core.Thread, _ core.Attention) bool { return t.Frozen == nil })
	if !hasEvent(h.events(a), "slot", "stood") {
		t.Fatal("the agent was not told its work stood still")
	}
}

// Without the job control (no cgroup tree) the hold does nothing.
func TestSleepHoldWithoutJobControl(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	h.e.Sleep.Prepare()
	h.e.Sleep.Resumed()
	h.e.Sleep.tick()
	if h.e.Sleep.HoldWhy() != "" || h.e.Sleep.State().Phase != "" {
		t.Fatal("a host without the cgroup tree held its queue")
	}
}
