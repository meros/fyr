# V0.heavy-hold-flake: a grant that lands during a held call's first ask is that call's, and a call counts as held only once it waits

→ Amends V0.heavy-hold-in-call.

`TestHeavyHoldAQueuedCallRunsOnItsGrantWithoutADenyOrAWake` failed about 1 run in 10 on main (`note ""`), and it failed a merge train. It was not a timing budget: the test and the code both had a race.

The window: a held call is registered (so that a grant during its first ask signals it) before it asks the gate. Inside that ask, `Acquire` queues the thread. Then `heavyGate` looks at the pool's queue to word the refusal. Between the two, another call's end (here the test's `HeavyDone`) can grant the slot. The look then finds the thread neither queued nor refused, and `heavyGate`'s last line let the command run: "neither held nor queued: the pool changed under us". It let it run without `trackHeavy` or `noteGrant`, so the command ran untracked. Its end would not give the share back until the idle sweep. The test saw this because `HeldCall` and the queue were already true inside the window, so it granted the slot before the call was really waiting.

(1) **A grant inside the ask is the call's.** When the look at the queue finds that the thread holds an admission now, the gate notes the grant (`noteGrant`) and asks once more. The command is then admitted through the tracked path, as any grant is. This is bounded at two more asks.

(2) **A call counts as held only once it waits.** `HeldCall`, and the heavy-job queue's `inCall` (V0.heavy-queue), are true only after the gate refused the call and it waits for a signal. A grant during the first ask still signals it, as before.

(3) **The guard's signals come after its state.** The guard releases the gate's next thread inside `guard.Run`, but stores its new state ("memory is fine", `gs.Short`) only after `Run` returns. A held call signalled by the release asked the gate again in between, read "memory is short", and was held for one more release. In production that costs a paced release cycle (the ping-pong of V0.gate-pool-one-turn in small). In `TestHeavyHoldTheGatesReleaseRunsTheHeldCall` no next release comes, so it timed out. While the guard's tick runs, `wakeHeld` now only notes the thread, and the tick signals those calls once it has stored its state. The choice whether to wake the thread is still made at once.

Evidence, with `go test -count=100 -run HeavyHold ./internal/engine/` beside four busy loops. On main: 11 failures at line 79 (`note ""`), 5 at line 185 (the gate hold not shown yet: the same early "held"), and 1 at line 218 (the owed wake, the same window). With (1) and (2) alone, one run of `TestHeavyHoldTheGatesReleaseRunsTheHeldCall` timed out, which is (3). With all three: 300 runs of each of the 7 HeavyHold tests beside four busy loops, no failure; the engine and agent packages pass.
