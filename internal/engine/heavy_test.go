// V0.209: heavy jobs run themselves. The gate admits a heavy command when it starts, its end gives the share back, and
// an admission nothing uses goes back; nobody calls anything.
package engine

import (
	"github.com/meros/fyr/internal/guard"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// poolEngine is the base of the load tests' engines (heavyEngine,
// undEngine, slotEngine, and the ones built on them): a bare engine with a
// pool of n slots on the engine's clock (V0.engine-loadrt).
func poolEngine(t *testing.T, n int) (*Engine, *slots.Pool, *time.Time) {
	t.Helper()
	e, _, now := bare(t)
	p := slots.New(n)
	p.Now = e.Now // one clock for the pool and the engine
	e.UseSlots(p)
	return e, p, now
}

// runningThreads makes k threads with a run going.
func runningThreads(t *testing.T, e *Engine, k int) []string {
	t.Helper()
	out := make([]string, k)
	for i := range out {
		out[i] = bareThread(t, e)
		running(e, out[i])
	}
	return out
}

// cgroupSignals gives e the default policy and a cgroups host of 8 CPUs and
// 16 GiB whose free memory is *free, with the stall that follows from it.
func cgroupSignals(e *Engine, free *float64) {
	e.SlotPolicy = resource.DefaultPolicy
	e.SlotSignals = func() resource.Signals {
		return resource.Signals{Provider: "cgroups", Headroom: free, Stall: shortStall(*free), CPU: 8, Memory: 16 << 30}
	}
}

func heavyEngine(t *testing.T, n int) (*Engine, *time.Time, string, string) {
	t.Helper()
	e, _, now := poolEngine(t, n)
	th := runningThreads(t, e, 2)
	return e, now, th[0], th[1]
}

func holds(e *Engine, id string) bool { _, ok := e.Slots.Holding(id); return ok }

func TestV209TheGateAdmitsAndTheEndReleases(t *testing.T) {
	t.Parallel()
	e, _, a, _ := heavyEngine(t, 1)
	if r := e.HeavyGate(HeavyCall{Thread: a, ToolUse: "tu"}); r != "" || holds(e, a) {
		t.Fatalf("a quick command: %q", r)
	}
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"}); r != "" || !holds(e, a) {
		t.Fatalf("not admitted: %q", r)
	}
	e.HeavyDone(a, "other") // some other tool's end
	if !holds(e, a) {
		t.Fatal("another call released it")
	}
	e.HeavyDone(a, "tu1")
	if holds(e, a) {
		t.Fatal("not released at its end")
	}
}

func TestV209AFullHostQueuesThenTheThreadIsToldToRunItAgain(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
	r := e.HeavyGate(HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "tu2"})
	if !strings.Contains(r, "queued") || !strings.Contains(r, "0 ahead") || !strings.Contains(r, "run the command again") || strings.Contains(r, "slot_") {
		t.Fatalf("refusal %q", r)
	}
	e.HeavyDone(a, "tu1")
	if !holds(e, b) || !told(e, b, "admitted now: run the command again") {
		t.Fatal("the queued thread was not admitted and told")
	}
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "tu3"}); r != "" {
		t.Fatalf("the admitted thread was refused: %q", r)
	}
}

// A subagent cannot be woken by a message, so its refusal says not to retry
// or wait (on 2026-11-19 one sent the same queued check four times), that the
// admission comes with its next tool call (V0.subagent-admission), and to
// report the job as queued if it ends first.
func TestASubagentIsToldNotToRetryAQueuedJob(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
	r := e.HeavyGate(HeavyCall{Thread: b, Class: "make check", ToolUse: "tu2", Subagent: true, Agent: "a1"})
	for _, want := range []string{"queued", "You are a subagent", "result of your next tool call", "Do not run it again before that", "say in your report that it is queued"} {
		if !strings.Contains(r, want) {
			t.Fatalf("refusal %q lacks %q", r, want)
		}
	}
}

func TestV209TheLastOfSeveralCallsReleases(t *testing.T) {
	t.Parallel()
	e, _, a, _ := heavyEngine(t, 2)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
	e.HeavyGate(HeavyCall{Thread: a, Class: "nix build", ToolUse: "tu2"})
	e.HeavyDone(a, "tu1")
	if !holds(e, a) {
		t.Fatal("released with a call still running")
	}
	e.HeavyDone(a, "tu2")
	if holds(e, a) {
		t.Fatal("not released after the last")
	}
}

func TestV209ABackgroundJobIsReleasedWhenItGoesQuiet(t *testing.T) {
	t.Parallel()
	e, now, a, _ := heavyEngine(t, 2)
	start := *now
	active := start
	e.SlotActive = func(owner string) (time.Time, bool) { return active, owner == a }
	guardDeps(t, e)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1", Background: true})
	e.HeavyDone(a, "tu1") // the call returns at once; the job goes on
	if !holds(e, a) {
		t.Fatal("released when the call returned")
	}
	active = start.Add(10 * time.Minute) // still using CPU
	setClock(now, start.Add(11*time.Minute))
	e.Tick()
	if !holds(e, a) {
		t.Fatal("released a busy job")
	}
	setClock(now, active.Add(guard.SlotIdle+time.Second))
	e.Tick()
	if holds(e, a) {
		t.Fatal("a quiet admission stayed")
	}
	if th, _ := e.Thread(a); len(th.Feed.Queue) != 0 {
		t.Fatalf("the agent was told: %+v", th.Feed.Queue)
	}
}

func TestV209ARunningCommandKeepsItsAdmissionWhileQuiet(t *testing.T) {
	t.Parallel()
	e, now, a, _ := heavyEngine(t, 2)
	start := *now
	e.SlotActive = func(owner string) (time.Time, bool) { return start, owner == a }
	guardDeps(t, e)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
	setClock(now, start.Add(guard.HeavyCallStale-time.Minute))
	e.Tick()
	if !holds(e, a) {
		t.Fatal("released under a running command")
	}
	setClock(now, start.Add(guard.HeavyCallStale+time.Minute)) // its result never came
	e.Tick()
	if holds(e, a) {
		t.Fatal("a lost result holds the share for ever")
	}
}

func TestV209ALearnedCommandNeverWaits(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavySoft = func(class string) bool { return class == "gradle assemble" }
	guardDeps(t, e)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "gradle assemble", ToolUse: "tu2"}); r != "" {
		t.Fatalf("refused: %q", r)
	}
	if s := e.Slots.Snapshot(); len(s.Waiting) != 0 || holds(e, b) {
		t.Fatalf("queued or admitted over the budget: %+v", s)
	}
	e.HeavyDone(a, "tu1")
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "gradle assemble", ToolUse: "tu3"}); r != "" || !holds(e, b) {
		t.Fatalf("with room it is admitted: %q", r)
	}
}

func TestV209SlotsOffAdmitsNothing(t *testing.T) {
	t.Parallel()
	e, _, a, _ := heavyEngine(t, 0)
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu"}); r != "" {
		t.Fatalf("%q", r)
	}
	e.HeavyDone(a, "tu")
}

// V0.guard-wake (decision 0036 E1): while the memory guard says memory is short, a new heavy command is held at the
// gate before anything that runs is frozen: also one from a thread that already holds an admission, and a learned
// one, which never queues. When memory recovers the thread is told to run it again.
func TestGuardWakeTheGateHoldsANewCommandWhileMemoryIsShort(t *testing.T) {
	t.Parallel()
	e, now, a, b := heavyEngine(t, 2)
	e.HeavySoft = func(class string) bool { return class == "gradle assemble" }
	free := 0.5
	e.SlotPolicy = resource.DefaultPolicy
	e.SlotSignals = func() resource.Signals {
		return resource.Signals{Provider: "cgroups", Headroom: &free, Stall: resource.StallOK, CPU: 8, Memory: 16 << 30}
	}
	e.SlotFreeze = func(string) bool { return true }
	e.SlotThaw = func(string) {}
	guardDeps(t, e)
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"}); r != "" || !holds(e, a) {
		t.Fatalf("not admitted while memory is fine: %q", r)
	}
	free = 0.04
	e.Tick() // the guard: memory short
	r := e.HeavyGate(HeavyCall{Thread: a, Class: "make e2e", ToolUse: "tu2"})
	if !strings.Contains(r, "memory is short on this host, so Fyr holds new heavy commands until it recovers") || !strings.Contains(r, "It did not run") {
		t.Fatalf("an admitted thread's new command ran: %q", r)
	}
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "gradle assemble", ToolUse: "tu4", Subagent: true, Agent: "a1"}); !strings.Contains(r, "You are a subagent") {
		t.Fatalf("subagent: %q", r)
	}
	// The thread's own agent is refused last, so the recovery is its own
	// (V0.subagent-admission).
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "gradle assemble", ToolUse: "tu3"}); !strings.Contains(r, "holds new heavy commands") {
		t.Fatalf("a learned command ran: %q", r)
	}
	free = 0.5
	setClock(now, now.Add(10*time.Second))
	e.Tick() // recovered
	// V0.gate-release-paced (#736): one thread at a time, the one held
	// first; the other's command waits its turn.
	recovered := "Memory has recovered on this host: run the heavy command Fyr held again."
	if told(e, b, recovered) {
		t.Fatal("both held threads were released at once")
	}
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "gradle assemble", ToolUse: "tu6"}); !strings.Contains(r, "one at a time") {
		t.Fatalf("b's command ran before its turn: %q", r)
	}
	for _, id := range []string{a} {
		if !told(e, id, recovered) {
			th, _ := e.Thread(id)
			t.Fatalf("%s not told: %+v", id, th.Feed.Queue)
		}
		// V0.guard-retry-wake: the agent ended its turn on the hold, so the
		// notice must wake it, not wait for the owner's next message.
		th, _ := e.Thread(id)
		woke := false
		for _, n := range th.Feed.Queue {
			woke = woke || (string(n.Urgency) == "wake" && strings.Contains(n.What, "Memory has recovered"))
		}
		if !woke {
			t.Fatalf("%s: the recovery notice does not wake: %+v", id, th.Feed.Queue)
		}
	}
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make e2e", ToolUse: "tu5"}); r != "" {
		t.Fatalf("held after memory recovered: %q", r)
	}
	setClock(now, now.Add(30*time.Second))
	e.Tick()
	if told(e, b, recovered) {
		t.Fatal("b released before a's command settled")
	}
	setClock(now, now.Add(time.Minute)) // guard.GateSettle after a ran
	e.Tick()
	if !told(e, b, recovered) {
		th, _ := e.Thread(b)
		t.Fatalf("b not told after a's command settled: %+v", th.Feed.Queue)
	}
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "gradle assemble", ToolUse: "tu7"}); r != "" {
		t.Fatalf("b held after its release: %q", r)
	}
}

// V0.gate-order-arrival: two threads held at the same timestamp keep
// their arrival order instead of breaking ties by thread id; a released thread
// held again keeps its earlier place, and ahead counts by the same order.
func TestGateReleaseBreaksTiedTimestampsByArrivalOrder(t *testing.T) {
	t.Parallel()
	e, now, a, b := heavyEngine(t, 2)
	c, d := bareThread(t, e), bareThread(t, e)
	running(e, c)
	running(e, d)
	e.HeavySoft = func(class string) bool { return class == "gradle assemble" }
	free := 0.5
	e.SlotPolicy = resource.DefaultPolicy
	e.SlotSignals = func() resource.Signals {
		return resource.Signals{Provider: "cgroups", Headroom: &free, Stall: resource.StallOK, CPU: 8, Memory: 16 << 30}
	}
	e.SlotFreeze = func(string) bool { return true }
	e.SlotThaw = func(string) {}
	guardDeps(t, e)

	// Hold the thread with the lexicographically larger id first at the exact
	// same clock reading, so id tie-breaking would release the second thread.
	first, second := a, b
	if first < second {
		first, second = second, first
	}
	free = 0.04
	e.Tick()
	if r := e.HeavyGate(HeavyCall{Thread: first, Class: "gradle assemble", ToolUse: "tu1"}); !strings.Contains(r, "holds new heavy commands") {
		t.Fatalf("first not held: %q", r)
	}
	if r := e.HeavyGate(HeavyCall{Thread: second, Class: "gradle assemble", ToolUse: "tu2"}); !strings.Contains(r, "holds new heavy commands") {
		t.Fatalf("second not held: %q", r)
	}

	free = 0.5
	setClock(now, now.Add(10*time.Second))
	e.Tick() // releases first
	recovered := "Memory has recovered on this host: run the heavy command Fyr held again."
	if !told(e, first, recovered) || told(e, second, recovered) {
		t.Fatalf("released in wrong order: first=%v second=%v", told(e, first, recovered), told(e, second, recovered))
	}

	// Two threads arriving at the same timestamp while draining are ordered by
	// arrival regardless of their ids, and ahead reflects that order.
	third, fourth := c, d
	if third < fourth {
		third, fourth = fourth, third
	}
	if r := e.HeavyGate(HeavyCall{Thread: third, Class: "gradle assemble", ToolUse: "tu3"}); !strings.Contains(r, "(1 ahead)") {
		t.Fatalf("third thread ahead count wrong: %q", r)
	}
	if r := e.HeavyGate(HeavyCall{Thread: fourth, Class: "gradle assemble", ToolUse: "tu4"}); !strings.Contains(r, "(2 ahead)") {
		t.Fatalf("fourth thread ahead count wrong: %q", r)
	}

	// If memory goes short again before first runs, first is held again and
	// keeps its original place ahead of second despite the equal timestamp.
	free = 0.04
	setClock(now, now.Add(5*time.Second))
	e.Tick()
	if r := e.HeavyGate(HeavyCall{Thread: first, Class: "gradle assemble", ToolUse: "tu5"}); !strings.Contains(r, "holds new heavy commands") {
		t.Fatalf("first not re-held: %q", r)
	}
	free = 0.5
	setClock(now, now.Add(guard.GateRerunWait))
	e.Tick()
	if told(e, second, recovered) {
		t.Fatal("re-held first lost its place to second")
	}
	if r := e.HeavyGate(HeavyCall{Thread: first, Class: "gradle assemble", ToolUse: "tu6"}); r != "" {
		t.Fatalf("re-held first was not released first: %q", r)
	}
}
