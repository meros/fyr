package guard

import (
	"slices"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// V0.no-freeze-with-room: a critical stall of the agents freezes nothing while
// half their memory is free and the owner's programs do not wait for memory.
func TestNoFreezeWithRoomWhileTheDesktopIsFine(t *testing.T) {
	stalled := func(headroom float64, desk *float64) resource.Signals {
		s := critical()
		s.Headroom, s.DeskMem = f(headroom), desk
		return s
	}
	hostCritical := stalled(0.8, f(0))
	hostCritical.Stall = resource.StallCritical
	nearOomd := stalled(0.8, f(0))
	nearOomd.UnitStall, nearOomd.OomdLimit = f(80), 85
	for _, c := range []struct {
		name   string
		sig    resource.Signals
		freeze bool
	}{
		{"room, the desktop is fine", stalled(0.85, f(0.1)), false},
		{"room, the desktop waits for memory", stalled(0.85, f(6)), true},
		{"room, the desktop cannot be read", stalled(0.64, nil), true},
		{"under half free", stalled(0.45, f(0)), true},
		{"the whole host stalls critically", hostCritical, true},
		{"near oomd's limit", nearOomd, true},
	} {
		h := &host{ok: true, sig: c.sig}
		in := inputs(&fakeView{growth: map[string]uint64{"a": 1e9, "b": 3e9}}, c.sig, hold("a", time.Hour), hold("b", time.Minute))
		st := Run(in, State{}, h.apply)
		if got := slices.Contains(h.kinds(), Freeze); got != c.freeze {
			t.Errorf("%s: froze %v, want %v", c.name, got, c.freeze)
		}
		if !st.Short {
			t.Errorf("%s: new jobs are not held", c.name)
		}
	}
}
