package engine

import (
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
)

// V0.guard-refreeze: the frozen job's memory is read before the freeze. The
// freeze reclaims its pages to swap (V0.guard-swap), so read after it a job of
// 3 GB read 0.4 GB, and the wake rule thawed it as fitting under the cap.
func TestGuardFreezeRecordsTheMemoryBeforeTheFreeze(t *testing.T) {
	t.Parallel()
	e, _, now := bare(t)
	p := slots.New(2)
	p.Now = e.Now
	e.UseSlots(p)
	a, b := bareThread(t, e), bareThread(t, e)
	running(e, a)
	running(e, b)
	p.Acquire(a, resource.Test)
	setClock(now, now.Add(time.Minute))
	p.Acquire(b, resource.Test)
	free := 0.02
	e.SlotPolicy = resource.DefaultPolicy
	e.SlotSignals = func() resource.Signals {
		return resource.Signals{Provider: "cgroups", Headroom: &free, Stall: shortStall(free)}
	}
	e.SlotGrowth = func(string) uint64 { return 1 << 30 }
	frozen := map[string]bool{}
	e.SlotFreeze = func(o string) bool { frozen[o] = true; return true }
	e.SlotThaw = func(o string) { delete(frozen, o) }
	e.SlotMem = func(o string) uint64 {
		if frozen[o] {
			return 400 << 20 // what the reclaim left in RAM
		}
		return 3 << 30
	}
	e.FrozenUsec = func(string, bool) (uint64, bool) { return 0, true }
	guardDeps(t, e)
	e.Tick()
	e.mu.Lock()
	fs := e.Guard.gs.Frozen
	e.mu.Unlock()
	if len(fs) != 1 || fs[0].Owner != b || fs[0].Mem != 3<<30 {
		t.Fatalf("frozen %+v, want %s at 3 GB (its memory before the freeze)", fs, b)
	}
}
