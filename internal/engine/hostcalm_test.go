package engine

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/calmline"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard/resource"
)

// V0.watch-host-idle: two threads wait for a calm host; the clock wakes the
// one that waited longest once the spell is long enough, and the other only
// after a fresh spell and the gap. A busy reading starts the spell again.
func TestHostCalmWakesOneThreadAtATime(t *testing.T) {
	t.Parallel()
	e, _, now := bare(t)
	t0 := readClock(now)
	busy := 0.05
	mech(e).sample = func() resource.Signals {
		b := busy
		return resource.Signals{Provider: "proc", HostBusy: &b, Stall: resource.StallOK, AgentsStall: resource.StallOK}
	}
	a, b := bareThread(t, e), bareThread(t, e)
	arm := func(id string) {
		t.Helper()
		if _, err := e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindRuleArm, Thread: id,
			Args: core.RuleArmArgs{ID: "w_calm", When: core.When{Kind: core.WhenHostIdle, Ms: 90_000}, Then: "notify", Note: "next issue"}}); err != nil {
			t.Fatal(err)
		}
	}
	arm(a)
	setClock(now, t0.Add(time.Second))
	arm(b)
	waiting := func(id string) bool {
		th, _ := e.Thread(id)
		return core.FindRule(&th, "w_calm") != nil
	}
	at := func(d time.Duration) {
		setClock(now, t0.Add(d))
		e.Tick()
	}
	at(10 * time.Second) // the spell starts
	at(60 * time.Second)
	if !waiting(a) || !waiting(b) {
		t.Fatal("woken before the host was calm for 90 s")
	}
	busy = 0.6
	at(70 * time.Second) // busy: the spell starts again
	busy = 0.05
	at(80 * time.Second)
	at(150 * time.Second)
	if !waiting(a) || !waiting(b) {
		t.Fatal("a busy reading did not start the spell again")
	}
	at(171 * time.Second)
	if waiting(a) || !waiting(b) {
		t.Fatalf("want the longest-waiting thread woken alone: a waits %v, b waits %v", waiting(a), waiting(b))
	}
	// b needs a whole spell from the grant, and at least the gap.
	at(171*time.Second + 2*time.Minute)
	if !waiting(b) {
		t.Fatal("b woken within the gap")
	}
	at(171*time.Second + calmline.Gap)
	if waiting(b) {
		t.Fatal("b not woken after the gap and a fresh spell")
	}
}

// V0.calm-line: a start waits for the charger, and is woken once it is there.
func TestStartWaitsForTheCharger(t *testing.T) {
	t.Parallel()
	e, _, now := bare(t)
	t0 := readClock(now)
	mech(e).sample = func() resource.Signals {
		b := 0.05
		return resource.Signals{Provider: "proc", HostBusy: &b, Stall: resource.StallOK, AgentsStall: resource.StallOK}
	}
	plugged := false
	e.Calm.Plugged = func() bool { return plugged }
	a := bareThread(t, e)
	if _, err := e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindRuleArm, Thread: a,
		Args: core.RuleArmArgs{ID: "w_start", When: core.When{Kind: core.WhenHostIdle, For: core.CalmStart}, Then: "notify", Note: "next issue"}}); err != nil {
		t.Fatal(err)
	}
	at := func(d time.Duration) bool {
		setClock(now, t0.Add(d))
		e.Tick()
		th, _ := e.Thread(a)
		return core.FindRule(&th, "w_start") != nil
	}
	at(10 * time.Second)
	if !at(10 * time.Minute) {
		t.Fatal("a start was woken on battery")
	}
	plugged = true
	if at(11 * time.Minute) {
		t.Fatal("not woken once plugged in")
	}
	th, _ := e.Thread(a)
	if th.HostCalm == nil || th.HostCalm.Kind != core.CalmStart || len(th.HostCalm.Starts) != 1 {
		t.Fatalf("the start is not on the thread: %+v", th.HostCalm)
	}
}

// V0.calm-line: two loops share the host's limit. A start counts while its
// thread or one it started works; a thread that waits does not count, nor
// does work from before the start, nor a start past its longest time.
func TestStartsRunning(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	loop := func(running bool, starts ...int) *core.Thread {
		th := &core.Thread{CreatedAt: ago(600), HostCalm: &core.HostCalmFact{Kind: core.CalmStart}}
		th.Running = running
		for _, m := range starts {
			th.HostCalm.Starts = append(th.HostCalm.Starts, ago(m))
		}
		return th
	}
	child := func(parent string, made int, running bool) *core.Thread {
		th := &core.Thread{Parent: parent, CreatedAt: ago(made)}
		th.Running = running
		return th
	}
	for name, c := range map[string]struct {
		threads map[string]*core.Thread
		want    int
	}{
		"just woken, no run yet":          {map[string]*core.Thread{"a": loop(false, 1)}, 1},
		"its run ended":                   {map[string]*core.Thread{"a": loop(false, 10)}, 0},
		"it runs":                         {map[string]*core.Thread{"a": loop(true, 10)}, 1},
		"its child runs":                  {map[string]*core.Thread{"a": loop(false, 10), "b": child("a", 9, true)}, 1},
		"it and its child are one":        {map[string]*core.Thread{"a": loop(true, 10), "b": child("a", 9, true)}, 1},
		"a grandchild counts":             {map[string]*core.Thread{"a": loop(false, 10), "b": child("a", 9, false), "c": child("b", 5, true)}, 1},
		"its child waits":                 {map[string]*core.Thread{"a": loop(false, 10), "b": child("a", 9, false)}, 0},
		"a child from before the start":   {map[string]*core.Thread{"a": loop(false, 10), "b": child("a", 30, true)}, 0},
		"two starts, a child of each":     {map[string]*core.Thread{"a": loop(false, 60, 10), "b": child("a", 50, true), "c": child("a", 9, true)}, 2},
		"two loops":                       {map[string]*core.Thread{"a": loop(true, 10), "b": loop(true, 20)}, 2},
		"past its longest time":           {map[string]*core.Thread{"a": loop(false, 130), "b": child("a", 125, true)}, 0},
		"a thread no start began":         {map[string]*core.Thread{"b": child("", 9, true)}, 0},
		"a chain that names itself, once": {map[string]*core.Thread{"b": child("b", 9, true)}, 0},
	} {
		if got := startsRunning(c.threads, now); got != c.want {
			t.Errorf("%s: %d starts run, want %d", name, got, c.want)
		}
	}
}
