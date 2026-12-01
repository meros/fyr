# V0.gate-pool-one-turn: a held heavy command waits in one place and gets one wake

→ Amends V0.209, V0.guard-wake, V0.gate-release-paced, V0.killed-job-wake. Closes #793.

Two things hold a heavy command back while memory is short or just recovered: the pool's queue (V0.209) and the memory gate's paced release (V0.gate-release-paced). Each one woke the thread when it let the command go, and neither one knew about the other. So one command could wake its thread again and again without running:

- The pool granted a queued thread its slot and woke it ("Your test job is admitted now"). The agent ran the command within seconds. The gate held it, because other threads still waited for the gate's one-at-a-time release: "the held heavy commands run one at a time (0 ahead)". The gate held a thread that has an admission, and a fresh grant was not an exception to that.
- The gate released a thread it held and woke it ("Memory has recovered on this host: run the heavy command Fyr held again"). Its admission had ended while it waited, so the pool queued the rerun at the back: "has no room for it yet, so it is queued (4 ahead)".

On 1 Dec, after #786, the host's event log showed seven wakes of the first kind and eight of the second, in five threads. Two threads went back and forth four times in three minutes.

The rule: **a heavy command that waits for memory waits in one queue at a time. It gets one "run it again" wake, and when it reruns after that wake, the other gate does not refuse it.**

(1) **A pool grant that the gate would hold goes on the gate's hold.** This applies when memory is short, or when the gate is still releasing its held threads and this thread's turn has not come. The engine does not wake the thread. It puts the thread on the gate's hold, and the thread keeps its admission. A thread that is already on the hold keeps its place. The thread's row shows that it waits at the gate (V0.gate-hold-visible). The gate's paced release is its one wake, and its rerun then runs on the admission it kept. The grant does not count as the gate's release, because that would let a command skip the gate's pacing and room check (V0.gate-release-room). In the load simulation, `concurrent-4-old` showed what happens then: the command was frozen one tick later.

(2) **A gate release that the pool would queue goes into the pool's queue.** This applies to a released thread that holds no admission and whose command is not a learned one. The engine asks the pool for the thread's admission. If the pool admits it now, the release wakes the thread as before. If the pool queues it, the gate sends no wake: the pool's grant is the thread's one wake. A learned command does not change, because it never queues.

No notice text changed. No wake was dropped: every held command still gets exactly one wake, from whichever gate releases it last. Nothing is admitted that the pool or the gate would not admit.

Tests: `TestGatePoolOneTurnAGrantWaitsItsTurnAtTheGateAndWakesOnce` and `TestGatePoolOneTurnAReleaseIntoAFullPoolQueuesInsteadOfWaking` (internal/engine/gate_pool_turn_test.go) fail without the fix with the two refusals above. The load simulation has a new invariant, `double-wake`. It fires when a thread with one held command is refused on the run that its wake asked for, or is woken twice for the same command. Neither counts when memory went short again in between, because a wake cannot promise memory stays fine (`rehold` covers that case). Before the fix it fired in `incident-retry` and `concurrent-4-old`. After the fix no scenario has it.

Nothing here appears while the owner types: the wake is a notice to the agent, and the gate hold is a row state.
