# V0.cancel-held-race: the owner's Cancel ends a held call even when it lands while the gate is still deciding

→ amends V0.heavy-hold-in-call and V0.heavy-queue (Cancel ends a held call with one deny).

**Why.** `TestHeavyQueueCancelEndsAHeldCall` failed 1 in 100 alone and 6 in 20 beside a full `make test`: the held call came back with no deny, so the command it held would have run after the owner cancelled it. V0.heavy-hold-flake has since made the test's helper wait until the call waits (`markWaiting`), so that test no longer reaches the window. The race is in the engine, though: `HeavyCancel` ends every registered call, waiting or not, and a real Cancel can land while the call's first ask is still in `heavyGate`.

`HeavyAdmit` registers the call as held first and then asks `heavyGate`. `heavyGate` queues the thread in the pool (`Slots.Acquire`) and afterwards reads the queue back to build its refusal. Two windows:

1. Cancel lands between the queueing and the read-back. `heavyGate` finds the thread neither holding nor queued, takes it as "the pool changed under us", and lets the command run. The end that Cancel sent to the held call is never read.
2. Cancel unqueued the thread first and ended the held calls only afterwards. A read-back between the two let the call run and drop its hold before the end was sent. Cancel then found no held call and sent a `[Fyr]` notice as well.

Widening the window with a 20 ms sleep before the read-back made the test fail every time. With that sleep and the fix, it passed 10 of 10.

1. `HeavyCancel` ends the held calls before it takes the thread out of the pool's queue.
2. When `heavyGate` lets a held call run, `HeavyAdmit` first checks whether an end is waiting for it. If one is, and the thread holds no admission, the call gets the end's deny ("cancelled by the owner; it did not run"), as it would have in the wait. A thread that does hold an admission was admitted, and its command runs.

Test: `TestHeavyQueueCancelDuringTheFirstAskEndsTheCall` cancels as soon as the pool has queued the thread, not once the call waits, in 50 iterations per run. On main with V0.heavy-hold-flake and without this fix it fails within the first few iterations; with the fix, `go test ./internal/engine/ -run TestHeavyQueueCancel -count=50` beside one busy loop per core: every run green.

A different flake turned up while checking this, `TestHeavyHoldTheGatesReleaseRunsTheHeldCall` (4 of 100 under load, also without this change). It is fixed in its own change.
