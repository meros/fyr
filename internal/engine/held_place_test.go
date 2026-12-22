// V0.held-call-keeps-place: a heavy call held at the gate keeps its place in
// the pool's queue when the idle sweep gives back its thread's admission, and
// one refused at the hold cap "with its place kept" really waits somewhere, so
// its turn wakes the thread once.
package engine

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

// heldGrowEngine: thread a holds an admission for "go test ./..." (tu1 runs)
// and a held call of it waits to grow for "yarn fix", which has no room.
func heldGrowEngine(t *testing.T) (e *Engine, now *time.Time, a string, room *bool, ch <-chan HeavyAnswer) {
	t.Helper()
	e, now, a, _ = heavyEngine(t, 2)
	needs := map[string]resource.Need{"go test ./...": {CPU: 1, Mem: 1 << 30}, "yarn fix": {CPU: 2, Mem: 4 << 30}}
	e.SlotClassNeed = func(_, class string) resource.Need { return needs[class] }
	r := true
	room = &r
	e.Slots.Admit = func(head resource.Holder, _ []resource.Holder) (bool, string, string) {
		if !*room {
			return false, "needs ≈ 4.0 GB memory, 1.0 GB free", resource.ResMem
		}
		return true, "", ""
	}
	if got := e.HeavyGate(HeavyCall{Thread: a, Class: "go test ./...", ToolUse: "tu1"}); got != "" {
		t.Fatalf("first: %q", got)
	}
	*room = false
	return e, now, a, room, admitAsync(t, e, context.Background(), HeavyCall{Thread: a, Class: "yarn fix", ToolUse: "tu2"})
}

// The sweep gives back an admission whose work went quiet: the hold goes, the
// held call's place in the queue stays, and room then runs the call.
func TestHeldCallKeepsItsPlaceWhenTheSweepGivesBackItsAdmission(t *testing.T) {
	t.Parallel()
	e, now, a, room, ch := heldGrowEngine(t)
	start := *now
	e.SlotActive = func(o string) (time.Time, bool) { return start, o == a }
	setClock(now, now.Add(guard.HeavyCallStale+time.Minute))
	e.sweepSlots()
	if holds(e, a) {
		t.Fatal("the idle admission was not given back")
	}
	if !e.waitsSomewhere(a) {
		t.Fatal("the held call lost its place in the queue with the admission")
	}
	if th, _ := e.Thread(a); !th.SlotQueued {
		t.Fatal("the thread does not show as waiting in the heavy queue")
	}
	*room = true
	e.Slots.Fill()
	if got := answer(t, ch); got.Deny != "" {
		t.Fatalf("denied: %q", got.Deny)
	}
	if !holds(e, a) || countTold(e, a, "admitted now") != 0 {
		t.Fatal("not admitted in its call, or woken besides")
	}
}

// A call refused at the hold cap whose place was lost meanwhile is put back in
// the queue before the refusal says its place is kept; its grant then wakes
// the thread exactly once.
//
// V0.hold-cap-test-flake: it runs on synctest's clock, which moves only when
// every goroutine of the test waits. So the cap cannot run out while the test
// still works, however long the host stalls it: the place always goes first.
func TestHoldCapRefusalReallyKeepsThePlace(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		e, _, a, b := heavyEngine(t, 1)
		e.HeavyHoldCap = 50 * time.Millisecond
		e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"})
		ch := admitAsync(t, e, context.Background(), HeavyCall{Thread: b, Class: "go test ./...", ToolUse: "tu2"})
		e.Slots.Unqueue(b) // the place goes by another path while the call is held
		e.syncSlotQueue()
		got := answer(t, ch)
		if !strings.Contains(got.Deny, "run the command again") {
			t.Fatalf("deny %q", got.Deny)
		}
		if !e.waitsSomewhere(b) {
			t.Fatal("refused with its place kept, but it waits nowhere: nothing will wake it")
		}
		if th, _ := e.Thread(b); !th.SlotQueued {
			t.Fatal("the thread does not show as waiting in the heavy queue")
		}
		e.HeavyDone(a, "tu1")
		if !holds(e, b) || countTold(e, b, "admitted now: run the command again") != 1 {
			t.Fatalf("not admitted and woken exactly once (told %d)", countTold(e, b, "admitted now"))
		}
	})
}
