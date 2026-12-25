# V0.heavy-hold-in-call: a heavy command that must wait waits inside its tool call, and runs when it is admitted

→ Amends V0.209 (3), V0.guard-wake, V0.gate-release-paced, V0.killed-job-wake, V0.subagent-admission. SPEC 8.3 "Heavy tool calls in the gate".

Until now a heavy command that could not start was refused: the gate hook denied it with the reason ("queued", "memory is short", "one at a time"), queued the thread, and woke it with a [Fyr] message when it was admitted, so the agent ran the command again. In one host's event log over 7 days (about 200 threads) the gate refused about 900 commands: roughly half for memory, 40% for a full pool, the rest in the paced release after memory recovered. After a refusal the agent ended its turn about 85% of the time. The wake came a median of 1.5 to 5 min later and at p90 22 to 31 min later; about a quarter got no wake within 6 h. Agents also ran the identical command again before any wake, over 100 times. Each refusal cost the agent two extra turns.

The rule: **the gate hook holds its answer until the command is admitted, and then lets it run.** No deny, no wake, no rerun.

(1) **Every wait.** The pool's queue (no room), the gate's hold (memory short), the gate's paced release, and the rerun of a job Fyr killed (`rerunWait`). It holds main agents, subagents and `run_in_background` calls alike. The hold keeps the thread where the gate put it, so the thread's row shows it as queued or held with the reason (V0.slot-queued-waits, V0.gate-hold-visible). It never looks finished, because its run is live. Neither the silent-turn watchdog nor no-progress counts it as silence: the call is an open tool call, and `SlotQueued` and `GateHold` are known waits.

(2) **The grant is the call's.** A pool grant (`slotGranted`) or a gate release (the guard's retry notice) for a thread that has a held call signals that call instead of waking the thread. The call asks the gate again. The admission is counted at that moment (trackHeavy, and noteGrant for a grant the pool made while it waited), not earlier. If the gate refuses again (the pool still has no room after the gate released it), the call keeps waiting.

(3) **One line on why time passed.** A command that ran after a wait gets `additionalContext` once: "Waited 3 min in Fyr's heavy-job queue (memory was short) before it started." The agent then knows why time passed, and that a timeout inside the job is not its fault.

(4) **The cap is 10 min.** Past it the call falls back to today's deny text. The thread keeps its place, and the grant or release then wakes it once, as before. The CLI's own timeout for the gate hook is 660 s (`timeout` on the SDK hook matcher), so the CLI never times the hook out first: a hook that timed out would let the command run unadmitted.

(5) **The owner ends the wait.** The owner's own message (not a notice) or Stop ends every held call of the thread at once, with a short deny: "Heavy job (make test): the owner's message ended Fyr's wait for room; it did not run. Its place in Fyr's heavy-job queue is kept: …". The agent then reads the message at that tool boundary. A held call is not "moved to the background" by the owner's message (V0.background-on-message), because it runs nothing yet. A process that ends (exit, restart, settle, archive) ends the wait and takes the thread out of the queue and off the gate's hold. `Engine.EndHeldCalls(thread, why, drop)` ends the wait for other owner actions, such as Cancel on the heavy-job queue.

(6) **The guidance shrinks.** The prompt says "Heavy commands may wait in Fyr's heavy-job queue before they start; do not work around it. Only after a long wait is one refused: its place is kept, and Fyr tells you in a [Fyr] message when to run it again."

The hook already answers on its own goroutine (`claude.Client` handles each control request in `go c.handle`), so a held hook blocks no other control request, message or interrupt. A held call costs one goroutine and no polling: it wakes only on a grant, a release, the owner, the process's end or the cap.

Tests: `internal/engine/heavyhold_test.go`. A queued call runs on its grant with the note and no wake. Past the cap there is one deny, and the grant wakes the thread once. The owner's Stop keeps the place. A process end leaves the queue. `EndHeldCalls` denies with its reason. The gate's release runs a call held while memory was short. `internal/agent/hold_test.go` runs against the fake CLI: the hook is answered on admission while another control request goes through, the gate matcher's timeout is 660, and the owner's message, Stop and the process's end each end the wait. The load simulation's invariants (`internal/engine/sim_test.go`) are unchanged: it drives `HeavyGate`, whose refusals are what the hold waits on.

Nothing here appears while the owner types. The hold is a row state (queued, held at the gate) that was there before. The owner's message ends a wait, but never the other way around: nothing takes the focus, opens a dialog or changes the composer.

*Amended by V0.queue-fast-fair: the wait inside the call lasts at most 55 min, and the CLI's timeout for the hook is 3600 s.*
