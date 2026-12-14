// V0.settled-leaves-queue: a thread the owner settled (or archived) leaves the
// heavy-job queue at the next tick, so the threads behind it move up and the
// inbox stops showing it in Moving without you.
package engine

import (
	"testing"

	"github.com/meros/fyr/internal/api"
)

func TestSettledThreadLeavesTheHeavyQueue(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"thread.settle"} {
		t.Run(action, func(t *testing.T) {
			e, _, a, b := heavyEngine(t, 1)
			if held, _ := e.Slots.Acquire(a, "test"); !held {
				t.Fatal("a was not admitted")
			}
			if held, _ := e.Slots.Acquire(b, "test"); held {
				t.Fatal("b was admitted; it should wait")
			}
			e.syncSlotQueue()
			if !e.queued(b) {
				t.Fatal("b does not wait")
			}
			if r := e.Command(api.Cmd{CommandID: "c1", Action: action, ThreadID: b}); !r.OK {
				t.Fatalf("%s: %+v", action, r)
			}
			e.sweepSlots()
			if e.queued(b) {
				t.Fatalf("after %s b still waits in the queue", action)
			}
			if th, _ := e.Thread(b); th.SlotQueued {
				t.Fatal("b's record still says it waits")
			}
			if !holds(e, a) {
				t.Fatal("a's admission went with b's place")
			}
		})
	}
}
