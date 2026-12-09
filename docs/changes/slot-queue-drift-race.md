# V0.slot-queue-drift-race: the slot-queue drift check no longer fires when the pool moves between one caller's sync and its check

→ amends V0.thread-invariants (`thread-slot-queue-drift`).

Why: the heavy-job pool has its own lock, not the engine's. A heavy command on one thread can join the pool's queue (`Acquire`) while another goroutine (the tick, or another thread's gate) sits between its `syncSlotQueue` and its `checkSlotQueueInvariant`. That check then read the new queue against a record whose own sync had not run yet, and reported `thread.slotQueued=false pool.waiting=true`; the waiting thread's sync wrote `slot.queued` in the same second. The records were right; the check was racy.

1. `syncSlotQueue` remembers, after it has written the records, the waiting list it applied.
2. `checkSlotQueueInvariant` holds the records to that list, and checks only while the pool's waiting list is still the same. When it has moved, the goroutine that moved it syncs and checks next, so no real drift is missed for long.
3. Test: `TestSlotQueueDriftIgnoresAQueueJoinedAfterTheSync` queues a thread between a sync and the check (no violation), then breaks the record after a full sync (one violation).
