# V0.heavy-queue: every heavy job that waits for, runs under or was stopped by Fyr is one entry of one queue, which the owner sees on the thread and the host and can act on

→ Amends V0.209, V0.slot-queued-waits, V0.gate-hold-visible, V0.gate-release-paced, V0.killed-job-wake, V0.rerun-classes, V0.freeze-visible, V0.164, V0.137, V0.load-card, V0.thread-load-header. Builds on V0.gate-pool-one-turn and V0.heavy-hold-in-call.

A heavy job could wait or stop in four places, and each one kept its own state, its own wake text and its own bit in the UI: the pool's queue (no room), the memory gate's hold (memory short, then a paced release), a job Fyr killed that waits to run again, and work the guard froze. None of them could say where a job was in relation to the others. Over seven days, three of these places refused about nine hundred commands, each in its own words. The gate and the pool passed some commands back and forth (V0.gate-pool-one-turn). A couple of hundred waits got no wake within six hours, and their threads looked finished. The owner could not see where a thread's job was, how long it would wait, or do anything about it.

(1) **One entry per thread's heavy job, with one state.** `resource.QueueEntry` (`internal/guard/resource/queue.go`) has `thread`, `state`, `class` or `command`, `why`, `place`, `since`, `wallSec`, `waitSec`, `mem`, `front`, `inCall` and `priority`. The states are:
- `queued`: the pool has no room yet.
- `held`: memory is short, so the gate holds the command.
- `turn`: memory has recovered, and the gate lets its held commands go one at a time.
- `killed`: Fyr killed the job to free memory, and it runs again later.
- `running`.
- `paused`: the guard froze it.
- `unadmitted`: heavy work runs that Fyr did not admit.

The first four are waiting states (`QueueState.Waiting`). The engine's `HeavyQueue` builds the list each time the load is read, from the pool's queue and holders, the gate's hold, the reruns that wait (`rerunWait`), the guard's frozen work and the undeclared flags. It keeps no store of its own, so it cannot drift from the places it reads. When a thread is in more than one place, the order of precedence is gate, then pool, then rerun, then frozen, then running, then undeclared.

(2) **One order.** Fyr's own tests (the deploy's and the updater's) go first. Then come the owner's Run now presses, the latest first. Then the higher project priority (V0.project-priority), then the one that has waited longest. `MergeQueue` interleaves the pool's queue and the gate's hold by that rule, and each list keeps its own order, so the owner's reorder (V0.137) and the gate's release order (`gateBefore`) stand. `place` is the place in that one order, counted from 1.

(3) **An estimated wait.** `EstimateWaits` uses each class's learned wall time (p90, `Learned.WallP90`). The running jobs end after their wall time. The waiting jobs take the lanes the running ones free, one after another. An entry the gate holds for memory, or a killed one, has no estimate, and neither does any entry behind it or behind one whose wall time is not learned: there memory decides, not time. The row then shows no figure instead of a wrong one.

(4) **The API.** `GET /api/load` has `queue` on each host (the sampler adds each running job's memory and the estimates). `GET /api/threads/{id}/load` has the thread's own entry as `queue`. The old fields (`heavy`/`slots`, `slotQueued`, `gateHold`, `frozen`, `job`, `paused`) stay until every front reads the queue. A host without the queue sends no `queue`, and the fronts keep its pool's words.

(5) **The thread's row and header say the state, in the same words on both fronts.** `entryText` (`web/src/heavy-queue.ts`) gives one line:
- "Queued 2nd · make test · ~3 min"
- "Held: memory short · make test"
- "Next after memory recovered 1st · go vet"
- "Running · make test · 1:20 · 2.1 GB"
- "Paused: memory · make test"
- "Killed · reruns when memory recovers · make test"

The shared row (`row-ui.tsx`) shows it where the job used to be. Undeclared work keeps its own words (V0.164). The header has a chip (`ThreadHeavyChip`) beside the meters on the desktop and on the chip row on the phone, because the phone's first row needs its 390 px for the title. A press opens the entry's card on the desktop or a sheet on the phone, with the reason and, while the job waits, Run now and Cancel.

(6) **A waiting entry's thread is waiting, never finished.** Each waiting state already sets a record that the list reads as Waiting in "Moving without you": the pool's queue sets `slotQueued` (V0.slot-queued-waits), the gate's hold and a killed job set `gateHold` (V0.gate-hold-visible, V0.killed-job-wake), and frozen work sets `frozen`. The queue only reads those places, so every waiting entry has one of these records. The engine tests check it for each state.

(7) **The host's queue.** `HeavyQueueList` shows the queue in its order: the waiting jobs with place, state, reason and estimate, then the ones that run, are paused or run undeclared. It is under the load card in the desktop rail's card (V0.load-card) and in the phone's load sheet. The rail's card is a hover card that closes when the pointer leaves the meter, so it has no buttons, and the owner acts from the thread's chip, which has the same buttons. The phone's sheet has them at 44 px for touch.

(8) **Run now and Cancel, owner only.** `host.heavyQueue {thread, action: front|cancel}` is an owner-only host command with a receipt, like `host.slotOrder`. No agent tool sends it.
- **Run now** puts the job first in the pool's queue (`Reorder`) and in the gate's order (`heavyFront` in `gateBefore`). The press lasts while the job waits. The job still waits for room and for memory: the pool admits it only when it fits, and the guard releases the gate one at a time only after memory has recovered. Nothing bypasses the freeze or oomd guards. `TestHeavyQueueRunNowNeverBypassesTheMemoryHold` checks this.
- **Cancel** drops a waiting job from every place it waits: the pool's queue (`Pool.Unqueue`, which leaves a held slot alone), the gate's hold and released list, and the rerun wait. The thread's gate hold ends. The agent gets one `[Fyr]` wake: "The owner cancelled your waiting heavy command (`…`) in this host's queue: it did not run…". When the agent's tool call waits inside the gate hook (V0.heavy-hold-in-call), Cancel ends it with `EndHeldCalls(thread, "cancelled by the owner", drop)`. The hook's deny, "Heavy job (…): cancelled by the owner; it did not run. It is out of Fyr's heavy-job queue…", is then the agent's one message, and no notice follows. That held call also sets the entry's `inCall`, which is read under `heavyMu` alone, never nested in `mu`.
- A press on a job that does not wait (it was admitted meanwhile, or another press got there first) gets a 409 with the reason.

(9) **Never interrupt the owner.** Only a press opens anything: the chip's card or sheet, and the load sheet. A new reading of the load changes the words, the order and the estimates in place. It does not move the focus, open or close a card, or change what a key does. Cancel asks once more in place, on its own button, because the agent is told the command did not run. That confirm lasts four seconds and stays on the same thread while the list reorders.

Tests:
- `internal/guard/resource/queue_test.go`: the merge order, Run now and Fyr's own tests first, the estimate's lanes, and no estimate for a memory hold or an unknown wall.
- `internal/engine/heavyqueue_test.go`: running and queued in one order, held, killed and paused, Run now first but waiting for room, Run now never past the memory hold, Cancel from the pool (one notice, never admitted later) and from the gate, and owner only.
- `internal/server/load_test.go`: `queue` in both endpoints.
- `web/test/heavy-queue.test.ts`: each state's line, ordinals and times, the host's order, and the same chip, list and row words on both fronts.
- The layout test's sections "V0.heavy-queue desktop" and "V0.heavy-queue phone" use `?mock=rail&queue=1`.
