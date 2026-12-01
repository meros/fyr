package guard

import (
	"fmt"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

// releaseGate lets the gate's held commands run again one thread at a time
// (V0.gate-release-paced): the first once memory is fine (the wake rule's
// test) and nothing thawed on this tick, each next one GateSettle after the
// one before it ran, or GateRerunWait after it was released when it did not
// run. Releasing every held thread at the first tick memory was no longer
// short sent them all at once into the room one of them had, and memory was
// short again within minutes (#736).
func (t *tick) releaseGate(sig resource.Signals, short, fine bool, thawed int) {
	now, st := t.in.Now, &t.st
	if t.in.GateHeld == 0 {
		st.GateReleased = time.Time{}
		return
	}
	if short || !fine || thawed > 0 {
		return
	}
	if last := st.GateReleased; !last.IsZero() {
		ran := t.in.GateRan
		settled := !ran.Before(last) && now.Sub(ran) >= GateSettle
		if !settled && now.Sub(last) < GateRerunWait {
			return
		}
	}
	if room, need, ok := t.gateRoom(sig); !ok {
		t.once("gate:room", fmt.Sprintf("guard: the gate holds its next command: it needs %s and %s is free above the reserve %s", resource.GB(float64(need)), resource.GB(room), SignalsLine(sig)))
		return
	}
	a := t.ask(Decision{Kind: ReleaseGate})
	for _, th := range a.Threads {
		st.GateReleased = now
		t.log("guard: released the gate's hold on thread=%s, %d still held: memory is fine %s", th, t.in.GateHeld-1, SignalsLine(sig))
		args := map[string]any{"retry": true} // V0.guard-wake (E1)
		if a.Killed != "" {
			args["rerun"] = a.Killed // V0.killed-job-wake
		}
		t.notify(th, args)
	}
}

// gateRoom says whether the next held command fits (V0.gate-release-room):
// the memory free above the reserve is at least what it is predicted to take.
// With a wake cap the stall alone says memory is fine, and on 1 Dec the gate
// let a 3 GB smoke run go at 23 % of 12 GB free, then the next a minute later
// at 27 %, and memory was short again within the minute. The need is capped
// at what the agents can hold above the reserve, so a command bigger than
// that still runs once the room is all free; and with no heavy work running
// the command runs anyway (one always runs, and nothing else would free room).
func (t *tick) gateRoom(sig resource.Signals) (room float64, need uint64, ok bool) {
	need = t.in.GateNext
	if need == 0 || sig.Headroom == nil || sig.Memory == 0 {
		return 0, need, true
	}
	if len(RunningHeavy(t.in.Held, t.flags, t.st.Frozen)) == 0 && len(t.st.Frozen) == 0 {
		return 0, need, true
	}
	reserve := sig.Reserve(t.in.Policy)
	room = max(0, *sig.Headroom-reserve) * float64(sig.Memory)
	return room, need, room >= min(float64(need), (1-reserve)*float64(sig.Memory))
}
