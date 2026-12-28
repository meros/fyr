package engine

import (
	"testing"
	"time"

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
	e.SlotSignals = func() resource.Signals {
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
	at(171*time.Second + HostCalmGap)
	if waiting(b) {
		t.Fatal("b not woken after the gap and a fresh spell")
	}
}
