package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.instant-gate-hold: a tiny/instant learned CLI helper is never held at the
// memory gate during recovery draining or mild memory short (headroom under
// reserve without full swap, critical stall or near oomd), while extreme
// pressure still holds it and real heavy commands keep full protection and
// recovery pacing.
func TestInstantGateHoldSkipsDrainingAndMildShort(t *testing.T) {
	t.Parallel()
	e, now, a, b := heavyEngine(t, 2)
	c := bareThread(t, e)
	running(e, c)

	e.HeavySoft = func(class string) bool {
		return class == "gradle assemble" || class == "local-mark review"
	}
	e.SlotClassTiny = func(_, class string) bool {
		return class == "local-mark review"
	}
	free := 0.5
	swapFull := false
	stall := resource.StallOK
	agentsStall := resource.StallOK
	var unitStall *float64
	oomdLimit := 0.0
	e.SlotPolicy = resource.DefaultPolicy
	e.SlotSignals = func() resource.Signals {
		return resource.Signals{
			Provider:    "cgroups",
			Headroom:    &free,
			SwapFull:    swapFull,
			Stall:       stall,
			AgentsStall: agentsStall,
			UnitStall:   unitStall,
			OomdLimit:   oomdLimit,
			CPU:         6,
			Memory:      31 << 30,
		}
	}
	e.SlotFreeze = func(string) bool { return true }
	e.SlotThaw = func(string) {}
	guardDeps(t, e)

	// 1. Mild memory short (headroom < reserve, swap not full, stall ok):
	// real heavy learned command is held; tiny learned command runs.
	free = 0.04
	e.Tick()
	if r := e.HeavyGate(HeavyCall{Thread: a, Class: "gradle assemble", ToolUse: "tu1"}); !strings.Contains(r, "memory is short") {
		t.Fatalf("heavy learned command not held during mild short: %q", r)
	}
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "gradle assemble", ToolUse: "tu2"}); !strings.Contains(r, "memory is short") {
		t.Fatalf("second heavy learned command not held during mild short: %q", r)
	}
	if r := e.HeavyGate(HeavyCall{Thread: c, Class: "local-mark review", ToolUse: "tu3"}); r != "" {
		t.Fatalf("tiny learned command held during mild short: %q", r)
	}
	e.HeavyDone(c, "tu3")

	// 2. Extreme memory short (critical stall, near oomd, or full swap):
	// tiny learned command IS held.
	agentsStall = resource.StallCritical
	if r := e.HeavyGate(HeavyCall{Thread: c, Class: "local-mark review", ToolUse: "tu4"}); !strings.Contains(r, "memory is short") {
		t.Fatalf("tiny learned command ran during critical stall: %q", r)
	}
	// Clear c's gate hold to test the other extreme cases cleanly.
	e.mu.Lock()
	delete(e.Guard.gateHeld, c)
	e.mu.Unlock()

	agentsStall = resource.StallOK
	swapFull = true
	if r := e.HeavyGate(HeavyCall{Thread: c, Class: "local-mark review", ToolUse: "tu5"}); !strings.Contains(r, "memory is short") {
		t.Fatalf("tiny learned command ran during short headroom + full swap: %q", r)
	}
	e.mu.Lock()
	delete(e.Guard.gateHeld, c)
	e.mu.Unlock()

	swapFull = false
	us := 55.0
	unitStall, oomdLimit = &us, 60.0
	if r := e.HeavyGate(HeavyCall{Thread: c, Class: "local-mark review", ToolUse: "tu6"}); !strings.Contains(r, "memory is short") {
		t.Fatalf("tiny learned command ran near oomd limit: %q", r)
	}
	e.mu.Lock()
	delete(e.Guard.gateHeld, c)
	e.mu.Unlock()
	unitStall, oomdLimit = nil, 0

	// 3. Recovery draining (!short && len(gateHeld) > 0):
	// a is released first; b stays held behind recovery pacing; tiny command on c runs immediately!
	free = 0.5
	setClock(now, now.Add(10*time.Second))
	e.Tick()
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "gradle assemble", ToolUse: "tu7"}); !strings.Contains(r, "one at a time") {
		t.Fatalf("heavy learned command bypassed recovery draining: %q", r)
	}
	if r := e.HeavyGate(HeavyCall{Thread: c, Class: "local-mark review", ToolUse: "tu8"}); r != "" {
		t.Fatalf("tiny learned command held during recovery draining: %q", r)
	}
	e.HeavyDone(c, "tu8")

	// 4. Thread b (which has a heavy command held at the gate) running a tiny
	// helper while waiting must run the helper AND keep b's gate hold intact.
	if r := e.HeavyGate(HeavyCall{Thread: b, Class: "local-mark review", ToolUse: "tu9"}); r != "" {
		t.Fatalf("tiny command on held thread blocked during draining: %q", r)
	}
	e.HeavyDone(b, "tu9")
	e.mu.Lock()
	_, bStillHeld := e.Guard.gateHeld[b]
	e.mu.Unlock()
	if !bStillHeld {
		t.Fatal("running tiny command cleared thread b's gateHeld entry")
	}
	thB, _ := e.Thread(b)
	if thB.GateHold == nil || thB.GateHold.Why == "" {
		t.Fatal("running tiny command cleared thread b's visible GateHold")
	}
}
