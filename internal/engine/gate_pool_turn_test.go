package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard/resource"
)

// gatePoolEngine is a pool of one slot behind the memory gate: free is the
// host's free memory, the third thread runs and does nothing heavy yet.
func gatePoolEngine(t *testing.T) (e *Engine, now *time.Time, a, b, c string, free *float64) {
	t.Helper()
	e, now, a, b = heavyEngine(t, 1)
	c = bareThread(t, e)
	running(e, c)
	e.HeavySoft = func(class string) bool { return class == "gradle assemble" }
	f := 0.5
	e.SlotPolicy = resource.DefaultPolicy
	e.SlotSignals = func() resource.Signals {
		return resource.Signals{Provider: "cgroups", Headroom: &f, Stall: shortStall(f), CPU: 8, Memory: 16 << 30}
	}
	e.SlotFreeze = func(string) bool { return true }
	e.SlotThaw = func(string) {}
	guardDeps(t, e)
	return e, now, a, b, c, &f
}

// wakes counts the thread's notices that tell it to run a heavy command again.
func wakes(e *Engine, id string) int {
	th, _ := e.Thread(id)
	n := 0
	for _, x := range th.Feed.Queue {
		if x.Urgency == core.Wake && (strings.Contains(x.What, "admitted now") || strings.Contains(x.What, "Memory has recovered")) {
			n++
		}
	}
	return n
}

// SPEC V0.gate-pool-one-turn: once memory is fine, a pool grant is the
// gate's release for that thread. On 1 Dec a thread was told "admitted now",
// ran the command within seconds, and the gate held it "one at a time
// (0 ahead)" because other threads still waited for its paced release.
func TestGatePoolOneTurnAGrantAfterRecoveryIsTheGatesRelease(t *testing.T) {
	e, now, a, b, c, free := gatePoolEngine(t)
	d := bareThread(t, e)
	running(e, d)
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"}); r != "" {
		t.Fatalf("a: %q", r)
	}
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "make test", ToolUse: "b1"}); !strings.Contains(r, "so it is queued") {
		t.Fatalf("b not queued: %q", r)
	}
	*free = 0.04
	e.Tick() // memory short
	for _, th := range []string{c, d} {
		if r := e.HeavyGate(HeavyCall{Thread: th, Class: "gradle assemble", ToolUse: th + "1"}); !strings.Contains(r, "holds new heavy commands") {
			t.Fatalf("%s's learned command: %q", th, r)
		}
	}
	*free = 0.5
	*now = now.Add(10 * time.Second)
	e.Tick()             // recovered: c is released first, d still waits its turn
	e.HeavyDone(a, "a1") // a's share goes to b
	if !holds(e, b) || !told(e, b, "admitted now") {
		th, _ := e.Thread(b)
		t.Fatalf("b not admitted: %+v", th.Feed.Queue)
	}
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "make test", ToolUse: "b2"}); r != "" {
		t.Fatalf("b's command after its admission was refused: %q", r)
	}
	tickFor(e, now, 5*time.Minute)
	if n := wakes(e, b); n != 1 || told(e, b, "Memory has recovered") {
		th, _ := e.Thread(b)
		t.Fatalf("b woken %d times, want 1: %+v", n, th.Feed.Queue)
	}
}

// SPEC V0.gate-pool-one-turn: a pool grant while memory is short, when the
// gate holds every new heavy command, goes on the gate's hold with the
// admission kept; the gate's release is the thread's one wake.
func TestGatePoolOneTurnAGrantWhileShortWaitsAtTheGateAndWakesOnce(t *testing.T) {
	e, now, a, b, _, free := gatePoolEngine(t)
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"}); r != "" {
		t.Fatalf("a: %q", r)
	}
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "make test", ToolUse: "b1"}); !strings.Contains(r, "so it is queued") {
		t.Fatalf("b not queued: %q", r)
	}
	*free = 0.04
	e.Tick()             // memory short
	e.HeavyDone(a, "a1") // a's share goes to b while memory is short
	if !holds(e, b) {
		t.Fatal("b not admitted")
	}
	if told(e, b, "admitted now") {
		th, _ := e.Thread(b)
		t.Fatalf("b woken while the gate holds every new heavy command: %+v", th.Feed.Queue)
	}
	if th, _ := e.Thread(b); th.GateHold == nil {
		t.Fatal("b not shown as waiting at the gate")
	}
	*free = 0.5
	tickFor(e, now, 2*time.Minute)
	if !told(e, b, "Memory has recovered") {
		th, _ := e.Thread(b)
		t.Fatalf("b not woken once memory recovered: %+v", th.Feed.Queue)
	}
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "make test", ToolUse: "b2"}); r != "" || !holds(e, b) {
		t.Fatalf("b's command after its wake: %q", r)
	}
	tickFor(e, now, 5*time.Minute)
	if n := wakes(e, b); n != 1 {
		th, _ := e.Thread(b)
		t.Fatalf("b woken %d times, want 1: %+v", n, th.Feed.Queue)
	}
}

// SPEC V0.gate-pool-one-turn: a thread the gate held whose admission ended
// meanwhile goes into the pool's queue at its release, not back to its agent
// to be queued there. On 1 Dec a thread was told "Memory has recovered", ran
// the command, and the pool queued it with 4 ahead.
func TestGatePoolOneTurnAReleaseIntoAFullPoolQueuesInsteadOfWaking(t *testing.T) {
	e, now, a, _, c, free := gatePoolEngine(t)
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "a1"}); r != "" {
		t.Fatalf("a: %q", r)
	}
	*free = 0.04
	e.Tick() // memory short
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make e2e", ToolUse: "a2"}); !strings.Contains(r, "holds new heavy commands") {
		t.Fatalf("a's second command: %q", r)
	}
	e.HeavyDone(a, "a1") // a's job ends: its admission goes back
	if holds(e, a) {
		t.Fatal("a still holds")
	}
	// c, which holds nothing, goes to the pool, which admits it.
	if r := e.HeavyGate(HeavyCall{Thread: c, Class: "make test", ToolUse: "c2"}); r != "" || !holds(e, c) {
		t.Fatalf("c: %q", r)
	}
	*free = 0.5
	*now = now.Add(10 * time.Second)
	e.Tick() // recovered: the gate releases a, and the pool is full
	tickFor(e, now, 3*time.Minute)
	if told(e, a, "Memory has recovered") {
		th, _ := e.Thread(a)
		t.Fatalf("a woken into a full pool: %+v", th.Feed.Queue)
	}
	e.HeavyDone(c, "c2")
	if !told(e, a, "admitted now") {
		th, _ := e.Thread(a)
		t.Fatalf("a not admitted once c ended: %+v", th.Feed.Queue)
	}
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make e2e", ToolUse: "a3"}); r != "" {
		t.Fatalf("a's command after its wake was refused: %q", r)
	}
	tickFor(e, now, 5*time.Minute)
	if n := wakes(e, a); n != 1 {
		th, _ := e.Thread(a)
		t.Fatalf("a woken %d times, want 1: %+v", n, th.Feed.Queue)
	}
}
