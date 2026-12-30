package engine

import (
	"context"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
)

// V0.shutdown-feed: a script that ends while the host shuts down lands its
// result, and the waking notice with it, after Close has stopped the effect
// runner, so nobody takes its agent.feed. The next host delivers it: Load's
// restart reduce feeds a notice that was already queued, not only one it
// queues itself (thread-waking-feed-stalled).
func TestAWakeQueuedAtShutdownIsDeliveredByTheNextHost(t *testing.T) {
	t.Parallel()
	e, st, dir := openEngine(t)
	old := &feeds{}
	e.Agents = old
	id, calm := bareThread(t, e), bareThread(t, e)
	for _, x := range []string{id, calm} {
		coretest.Patch(e, x, func(th *core.Thread, _ time.Time) []core.Event {
			th.Running, th.Starting = false, nil // the agent ended its turn
			return nil
		})
	}
	started := make(chan struct{})
	e.Scripts = func(_ context.Context, _ string, _ []string) (string, int, error) {
		close(started)
		<-e.context().Done() // it ends while Close waits for it
		return "measured", 0, nil
	}
	if out, isErr := callAs(t, e, id, "run_request", map[string]any{"command": "make measure", "why": "Measure"}); isErr {
		t.Fatalf("run_request: %s", out)
	}
	th, _ := e.Thread(id)
	o := findOffer(th.Offers, "run-1")
	if r := e.Command(api.Cmd{CommandID: "p1", Action: "action.run", ThreadID: id, Args: core.Args{"on": "thread", "action": o.ID, "digest": o.Digest}}); !r.OK {
		t.Fatalf("press: %+v", r)
	}
	<-started
	e.Close()
	th, _ = e.Thread(id)
	if core.OldestWakingNotice(&th, e.Now()).IsZero() || old.fed(id) {
		t.Fatalf("setup: want an undelivered waking notice, fed=%t queue %+v", old.fed(id), th.Feed.Queue)
	}

	e2, _ := restartEngine(t, dir, st)
	ag := &feeds{}
	e2.Agents = ag
	if err := e2.ResumeEffects(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the next host feeds the queued wake", func() bool { return ag.fed(id) })
	if ag.fed(calm) {
		t.Fatal("a thread with nothing to wake it is fed")
	}
}
