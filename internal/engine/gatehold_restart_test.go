package engine

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
)

// V0.gate-hold-restart: on 9 Dec nine threads whose heavy command the gate
// held ended their turns on "Fyr tells you when it is its turn"; a
// self-update restarted Fyr, the hold (in memory only) was gone, and none of
// them was ever woken. A restart now wakes each such thread once.
func TestARestartWakesTheThreadsTheGateHeld(t *testing.T) {
	t.Parallel()
	e, st, dir := openEngine(t)
	held, calm := bareThread(t, e), bareThread(t, e)
	why := "memory is short on host-a; the node command runs when it recovers"
	for _, id := range []string{held, calm} {
		coretest.Patch(e, id, func(th *core.Thread, now time.Time) []core.Event {
			th.Running, th.Starting = false, nil // the agent ended its turn
			if id == held {
				th.GateHold = &core.GateHold{Since: now, Why: why}
			}
			return nil
		})
	}
	if th, _ := e.Thread(held); th.Running || th.GateHold == nil {
		t.Fatalf("setup: %+v", th)
	}
	e2, _ := restartEngine(t, dir, st)
	th, _ := e2.Thread(held)
	if th.GateHold != nil {
		t.Fatalf("the hold outlived the host: %+v", th.GateHold)
	}
	n := 0
	for _, x := range th.Feed.Queue {
		if strings.Contains(x.What, "Fyr restarted while it held your heavy command back") {
			n++
			if x.Urgency != core.Wake {
				t.Fatalf("the wake-up does not wake: %+v", x)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d wake-ups, want 1: %+v", n, th.Feed.Queue)
	}
	if told(e2, calm, "Fyr restarted while it held") {
		t.Fatal("a thread the gate did not hold is woken")
	}
}

// feeds records the agent.feed effects the engine sends.
type feeds struct {
	mu  sync.Mutex
	got []string
}

func (f *feeds) Do(th string, ef core.Effect) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ef.Kind == core.EffectFeed {
		f.got = append(f.got, th)
	}
	return nil
}

func (f *feeds) fed(th string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.got, th)
}

// V0.restart-feed: the restart queued the wake-up of V0.gate-hold-restart,
// but Load dropped the reduce's agent.feed (the agents were not wired yet),
// so the notice sat in the queue and no turn started
// (thread-waking-feed-stalled). The feed now runs once the runners are set.
func TestARestartDeliversTheWakeItQueues(t *testing.T) {
	t.Parallel()
	e, st, dir := openEngine(t)
	held, calm := bareThread(t, e), bareThread(t, e)
	for _, id := range []string{held, calm} {
		coretest.Patch(e, id, func(th *core.Thread, now time.Time) []core.Event {
			th.Running, th.Starting = false, nil
			if id == held {
				th.GateHold = &core.GateHold{Since: now, Why: "memory is short on host-a"}
			}
			return nil
		})
	}
	e2, _ := restartEngine(t, dir, st)
	ag := &feeds{}
	e2.Agents = ag
	if err := e2.ResumeEffects(); err != nil {
		t.Fatal(err)
	}
	// The effects run on their own goroutine (Engine.start).
	deadline := time.Now().Add(10 * time.Second)
	for !ag.fed(held) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !ag.fed(held) {
		th, _ := e2.Thread(held)
		t.Fatalf("the restart's wake-up was never fed to the agent: queue %+v", th.Feed.Queue)
	}
	if ag.fed(calm) {
		t.Fatal("a thread with nothing to wake it is fed")
	}
}
