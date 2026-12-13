// V0.heavy-hold-in-call: a heavy command that must wait waits in its tool
// call, and runs when it is admitted: no deny, no wake, no rerun.
package engine

import (
	"context"
	"github.com/meros/fyr/internal/core"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// admitAsync runs HeavyAdmit for c on its own goroutine, as the hook does,
// and waits until the call is held.
func admitAsync(t *testing.T, e *Engine, ctx context.Context, c HeavyCall) <-chan HeavyAnswer {
	t.Helper()
	out := make(chan HeavyAnswer, 1)
	go func() { out <- e.HeavyAdmit(ctx, c) }()
	deadline := time.Now().Add(5 * time.Second)
	for !e.HeldCall(c.Thread) || !e.waitsSomewhere(c.Thread) {
		select {
		case a := <-out:
			t.Fatalf("the call was answered at once: %+v", a)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the call was never held")
		}
		time.Sleep(time.Millisecond)
	}
	return out
}

func answer(t *testing.T, ch <-chan HeavyAnswer) HeavyAnswer {
	t.Helper()
	select {
	case a := <-ch:
		return a
	case <-time.After(5 * time.Second):
		t.Fatal("the held call was never answered")
	}
	return HeavyAnswer{}
}

func countTold(e *Engine, id, what string) int {
	th, _ := e.Thread(id)
	n := 0
	for _, x := range th.Feed.Queue {
		if strings.Contains(x.What, what) {
			n++
		}
	}
	return n
}

// A full pool: the call waits in the queue, shown as queued, and runs when
// the slot is its own, with one line on why time passed and no wake.
func TestHeavyHoldAQueuedCallRunsOnItsGrantWithoutADenyOrAWake(t *testing.T) {
	t.Parallel()
	e, now, a, b := heavyEngine(t, 1)
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"}); r != "" {
		t.Fatalf("a: %q", r)
	}
	ch := admitAsync(t, e, context.Background(), HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "tu2"})
	if th, _ := e.Thread(b); !th.SlotQueued {
		t.Fatal("the held call's thread does not show as queued")
	}
	if holds(e, b) || e.HeavyOpenCalls(b) != 0 {
		t.Fatal("admitted before its grant")
	}
	setClock(now, now.Add(3*time.Minute))
	e.HeavyDone(a, "tu1")
	got := answer(t, ch)
	if got.Deny != "" {
		t.Fatalf("denied: %q", got.Deny)
	}
	if got.Note != "Waited 3 min in Fyr's heavy-job queue (the host had no room for it) before it started." {
		t.Fatalf("note %q", got.Note)
	}
	if !holds(e, b) || e.HeavyOpenCalls(b) != 1 {
		t.Fatal("the grant is not the call's: not held or not tracked")
	}
	if countTold(e, b, "admitted now") != 0 {
		t.Fatal("the thread was woken for a command that ran in its call")
	}
	if th, _ := e.Thread(b); th.SlotQueued {
		t.Fatal("still shown as queued")
	}
	e.HeavyDone(b, "tu2")
	if holds(e, b) {
		t.Fatal("the call's end did not give the slot back")
	}
}

// Past the cap the call falls back to today's deny; the place is kept and the
// grant then wakes the thread once.
func TestHeavyHoldPastTheCapDeniesOnceAndTheGrantWakesOnce(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyHoldCap = 20 * time.Millisecond
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
	got := e.HeavyAdmit(context.Background(), HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "tu2"})
	if !strings.Contains(got.Deny, "queued (0 ahead") || !strings.Contains(got.Deny, "run the command again") {
		t.Fatalf("deny %q", got.Deny)
	}
	if e.HeldCall(b) || !e.waitsSomewhere(b) {
		t.Fatal("the place was not kept, or the call still counts as held")
	}
	e.HeavyDone(a, "tu1")
	if !holds(e, b) || countTold(e, b, "admitted now: run the command again") != 1 {
		t.Fatal("not admitted and woken exactly once")
	}
}

// The owner's Stop or message ends the wait at once: a short deny that says
// the place is kept, and the grant later wakes the thread once.
func TestHeavyHoldTheOwnersStopEndsTheWaitAndKeepsThePlace(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
	ctx, cancel := context.WithCancelCause(context.Background())
	ch := admitAsync(t, e, ctx, HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "tu2"})
	cancel(core.HoldEnded{Why: "the owner pressed Stop, which ended Fyr's wait for room"})
	got := answer(t, ch)
	want := "Heavy job (go test ./...): the owner pressed Stop, which ended Fyr's wait for room; it did not run. Its place in Fyr's heavy-job queue is kept"
	if !strings.HasPrefix(got.Deny, want) {
		t.Fatalf("deny %q", got.Deny)
	}
	e.HeavyDone(a, "tu1")
	if countTold(e, b, "admitted now") != 1 {
		t.Fatal("the kept place did not wake the thread once")
	}
}

// The process's end (a settle, an archive, an exit) drops the thread from the
// queue: nothing is left to wake, and the next thread gets the slot.
func TestHeavyHoldAProcessEndLeavesTheQueue(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
	ctx, cancel := context.WithCancel(context.Background())
	ch := admitAsync(t, e, ctx, HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "tu2"})
	cancel()
	got := answer(t, ch)
	if !strings.Contains(got.Deny, "out of Fyr's heavy-job queue") || e.waitsSomewhere(b) {
		t.Fatalf("deny %q, still waits=%t", got.Deny, e.waitsSomewhere(b))
	}
	e.HeavyDone(a, "tu1")
	if holds(e, b) || countTold(e, b, "admitted now") != 0 {
		t.Fatal("a thread whose process ended was admitted or woken")
	}
}

// EndHeldCalls (the queue's Cancel) ends the wait with its reason.
func TestHeavyHoldEndHeldCallsDeniesWithTheReason(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
	ch := admitAsync(t, e, context.Background(), HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "tu2"})
	if n := e.EndHeldCalls(b, "cancelled by the owner", true); n != 1 {
		t.Fatalf("ended %d", n)
	}
	got := answer(t, ch)
	if !strings.HasPrefix(got.Deny, "Heavy job (go test ./...): cancelled by the owner; it did not run. It is out of") {
		t.Fatalf("deny %q", got.Deny)
	}
}

// Memory short: the gate holds a new command of an admitted thread in its
// call; the gate's release runs it, with no "Memory has recovered" wake.
func TestHeavyHoldTheGatesReleaseRunsTheHeldCall(t *testing.T) {
	t.Parallel()
	e, now, a, _ := heavyEngine(t, 2)
	free := 0.5
	e.SlotPolicy = resource.DefaultPolicy
	e.SlotSignals = func() resource.Signals {
		return resource.Signals{Provider: "cgroups", Headroom: &free, Stall: resource.StallOK, CPU: 8, Memory: 16 << 30}
	}
	e.SlotFreeze = func(string) bool { return true }
	e.SlotThaw = func(string) {}
	guardDeps(t, e)
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"}); r != "" {
		t.Fatalf("a: %q", r)
	}
	free = 0.04
	e.Tick()
	ch := admitAsync(t, e, context.Background(), HeavyCall{Thread: a, Class: "make e2e", ToolUse: "tu2"})
	if th, _ := e.Thread(a); th.GateHold == nil {
		t.Fatal("the held call's thread does not show as held at the gate")
	}
	free = 0.5
	setClock(now, now.Add(10*time.Second))
	e.Tick()
	got := answer(t, ch)
	if got.Deny != "" || !strings.Contains(got.Note, "(memory was short)") {
		t.Fatalf("answer %+v", got)
	}
	if countTold(e, a, "Memory has recovered") != 0 {
		t.Fatal("woken for a command that ran in its call")
	}
	if th, _ := e.Thread(a); th.GateHold != nil {
		t.Fatal("still shown as held")
	}
}

// A call denied with its place kept is still owed its wake when another held
// call of the thread (a subagent's) takes the grant: both hear of it.
func TestHeavyHoldAnOwedWakeIsNotSwallowedByAnotherHeldCall(t *testing.T) {
	t.Parallel()
	e, _, a, b := heavyEngine(t, 1)
	e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
	ctx, cancel := context.WithCancelCause(context.Background())
	ch := admitAsync(t, e, ctx, HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "tu2"})
	cancel(core.HoldEnded{Why: "the owner's message ended Fyr's wait for room"})
	answer(t, ch)
	sub := admitAsync(t, e, context.Background(), HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "tu3", Subagent: true, Agent: "a1"})
	e.HeavyDone(a, "tu1")
	if got := answer(t, sub); got.Deny != "" {
		t.Fatalf("the subagent's held call: %+v", got)
	}
	if countTold(e, b, "job is admitted now: run the command again.") != 1 || countTold(e, b, "subagent") != 0 {
		th, _ := e.Thread(b)
		t.Fatalf("the owed wake was swallowed or misrouted: %+v", th.Feed.Queue)
	}
}
