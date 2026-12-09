package engine

import (
	"testing"

	"github.com/meros/fyr/internal/slots"
)

// V0.slot-queue-drift-race: a heavy command that joins the pool's queue
// between another caller's syncSlotQueue and its checkSlotQueueInvariant is
// not drift: its own sync follows the Acquire. The check flagged it on a
// laptop as thread.slotQueued=false pool.waiting=true.
func TestSlotQueueDriftIgnoresAQueueJoinedAfterTheSync(t *testing.T) {
	e, st, _ := bare(t)
	e.UseSlots(slots.Open(1, st))
	out := invLog(t, e)
	holder := bareThread(t, e)
	x := bareThread(t, e)
	if held, _ := e.Slots.Acquire(holder, "build"); !held {
		t.Fatal("the first thread should hold the one slot")
	}

	e.syncSlotQueue() // caller B: nobody waits
	if held, _ := e.Slots.Acquire(x, "build"); held {
		t.Fatal("the second thread should wait") // caller A, before its own sync
	}
	e.checkSlotQueueInvariant() // caller B's check
	if n := invLines(out, InvThreadSlotQueueDrift); n != 0 {
		t.Fatalf("a queue joined after the sync was flagged as drift:\n%s", out)
	}

	e.syncSlotQueue() // caller A's sync
	e.checkSlotQueueInvariant()
	if th, _ := e.Thread(x); !th.SlotQueued {
		t.Fatal("the sync should record the waiting thread")
	}
	if n := invLines(out, InvThreadSlotQueueDrift); n != 0 {
		t.Fatalf("drift after a full sync:\n%s", out)
	}

	// A record that disagrees with what the sync applied is still drift.
	e.mu.Lock()
	e.threads[x].SlotQueued = false
	e.mu.Unlock()
	e.checkSlotQueueInvariant()
	if n := invLines(out, InvThreadSlotQueueDrift); n != 1 {
		t.Fatalf("want 1 %s, got %d:\n%s", InvThreadSlotQueueDrift, n, out)
	}
}
