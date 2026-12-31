# V0.watchdog-guard-frozen: a thread whose work Fyr's memory guard froze is not "not responding", and Fyr does not restart it out from under the freeze

→ SPEC 6.2a (claim 5). Amends V0.143 (2) and (3); the same exception as V0.153 (3) makes for a thrashing host and the owner's freeze makes for a frozen CLI. Follows V0.freeze-visible and V0.restart-frozen-job.

*Amended by V0.ack-from-thaw: both checks count from the thaw the engine recorded, not from a look that happened to see the freeze.*

The cause: the memory guard froze a thread's heavy job (`cargo bench`) and, with every agent slot taken, did not thaw it. The agent's CLI waited on that job and took no message, so after `AckTimeout` the watchdog marked it "Agent not responding … a background task holds the process" and offered Restart. That line took the place of "Frozen by Fyr" and asked the owner for something that could not help. The owner pressed Restart. A restart does not thaw the job, and its kill takes the CLI's process group, which a job in the thread's `job/` group need not be in. So the job stayed frozen after the restart. The new process's note also said "Its background tasks ended with it", which was false.

The change (`internal/agent/watchdog.go`):

1. **The ack check waits.** While the thread's `Frozen` record stands (V0.freeze-visible), a message the CLI has not acknowledged is looked at again every quarter `AckTimeout` (at most every second), with no limit. Once the check sees the work thawed, the CLI gets a whole `AckTimeout` from that moment before it can count as unresponsive. The thread meanwhile reads "Frozen by Fyr: …" (claim 11a) on the row, the header chip and the line above the composer, desktop and phone alike, with no Restart.
2. **The silent-turn check** (V0.143's watchSilence) marks nothing while the record stands either.
3. **The automatic restart holds.** A process marked unresponsive before the freeze is not restarted while it lasts. daemon.log says "restart held: Fyr's memory guard holds its work frozen (…)". The restart comes once the work is thawed, if the process is still unresponsive. The owner's Restart stays.
4. **The restart note is honest.** When the owner restarts a thread whose work is frozen, the new process is told that the memory guard holds some of its work frozen outside the process. That work, and the background tasks it names, may not have ended with the restart, so the agent checks what still runs before it starts any of it again. Without a freeze the note is unchanged.

Not changed: when the guard freezes, thaws or kills a job, and V0.restart-frozen-job's reach across scopes. A restart still does not end the thread's `job/` group. A process marked unresponsive before the freeze keeps its mark (and its Restart button) until it answers. Only the automatic restart waits.

Tests: `internal/agent/watchdog_frozen_test.go` (`TestAckCheckWaitsWhileGuardFreezesTheJob`, `TestAutoRestartHoldsWhileGuardFreezesTheJob`, `TestRestartNoteKeepsTheFrozenJob`); `-count=50` beside three busy loops passes.
