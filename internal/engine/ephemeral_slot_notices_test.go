package engine

import (
	"testing"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard/resource"
)

// V0.ephemeral-slot-notices: releasing a thread's slot drops stale slot.memory
// and thawed slot.pause notices (while HeavyDone mid-turn drops only
// slot.memory so PostToolUse can still explain a freeze-induced timeout, and
// kill notices stay intact).
func TestSlotReleaseDropsEphemeralSlotNotices(t *testing.T) {
	t.Parallel()

	t.Run("dropSlot", func(t *testing.T) {
		e, p, _ := poolEngine(t, 2)
		a := runningThreads(t, e, 1)[0]
		p.Acquire(a, resource.Test)
		e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotMemory, Thread: a, Args: core.SlotMemoryArgs{Why: "memory: 6 % free", Grew: 500_000_000}})
		e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotPause, Thread: a, Args: map[string]any{"resumed": true, "frozen": "30 s"}})

		if !e.dropSlot(a) {
			t.Fatal("setup: dropSlot did not release slot")
		}
		th, _ := e.Thread(a)
		if len(th.Feed.Queue) != 0 {
			t.Fatalf("ephemeral notices survived dropSlot: %+v", th.Feed.Queue)
		}
	})

	t.Run("dropSlot-keeps-kill", func(t *testing.T) {
		e, p, _ := poolEngine(t, 2)
		a := runningThreads(t, e, 1)[0]
		p.Acquire(a, resource.Test)
		e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotMemory, Thread: a, Args: core.SlotMemoryArgs{Why: "memory: 6 % free", Grew: 500_000_000}})
		e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotPause, Thread: a, Args: map[string]any{"killed": "make test"}})

		if !e.dropSlot(a) {
			t.Fatal("setup: dropSlot did not release slot")
		}
		if told(e, a, "Memory is short") {
			t.Fatal("stale slot.memory survived dropSlot")
		}
		if !told(e, a, "Fyr killed your heavy job") {
			t.Fatal("kill notice was dropped by dropSlot")
		}
	})

	t.Run("HeavyDone-drops-memory-keeps-thaw", func(t *testing.T) {
		e, _, a, _ := heavyEngine(t, 2)
		if r := e.HeavyGate(HeavyCall{Thread: a, Class: "make test", ToolUse: "tu1"}); r != "" {
			t.Fatalf("setup: HeavyGate denied: %q", r)
		}
		e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotMemory, Thread: a, Args: core.SlotMemoryArgs{Why: "memory: 6 % free", Grew: 500_000_000}})
		e.Apply(core.Input{Source: core.Observer(core.ObsHost), Kind: core.KindSlotPause, Thread: a, Args: map[string]any{"resumed": true, "frozen": "2 min"}})

		e.HeavyDone(a, "tu1")
		if told(e, a, "Memory is short") {
			t.Fatal("stale slot.memory survived HeavyDone")
		}
		if !told(e, a, "Your heavy job runs again: Fyr thawed it.") {
			t.Fatal("mid-turn thaw notice was dropped before PostToolUse")
		}
	})
}
