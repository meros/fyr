# V0.killed-job-wake: a heavy job Fyr kills for memory wakes its thread once a rerun would be admitted

→ Amends V0.rerun-classes, V0.oomd-frozen-work, V0.guard-wake, V0.gate-hold-visible. When the guard kills a heavy job, either a rerunnable class (V0.rerun-classes) or work it ends before systemd-oomd can (V0.oomd-frozen-work), the thread was told to run it again once memory had recovered. So the agent ended its turn and waited for a `[Fyr]` message. No message came. Only a command that the gate *held* gets one (V0.guard-wake), and a killed job is in no queue: no hold at the gate and no wait in the pool. The thread showed as finished while its work was not done, until the owner asked why it was stuck.

(1) **A kill holds the thread at the gate.** Both kill paths emit the new guard decision `HoldKilled {Thread, Entry}`. The engine puts the thread on the gate's hold (`gateHeld`) with the killed job as its class and as `killed`. A thread that is already held keeps its place. A released thread that has not run its command yet keeps its turn.

(2) **The thread shows as waiting on the host meanwhile.** The hold sets the thread's gate hold (V0.gate-hold-visible): "Fyr killed its heavy job (…) to free memory on …; it is told to run it again once memory has recovered". The list shows a claim that it is waiting, not that it is finished.

(3) **One wake-up, from the gate's paced release.** Once memory is fine and the job fits (V0.gate-release-paced, V0.gate-release-room), the guard releases the thread like any held thread. `ReleaseGate` now answers with `Killed`, and the notice is a wake: "Memory has recovered on this host: run the heavy job Fyr killed (`…`) again if you still need it." The release takes the thread off the hold, so the notice is sent once.

(4) **A rerun before that does not cause a second wake-up.** If the agent runs the job again while the thread is held: when the gate holds that command, the hold now names the held command and its release sends the usual held-command notice. When the gate lets it go on to the pool (a thread with no admission is queued there, V0.rerun-classes), the killed entry is dropped. The pool's "admitted now" is then the one wake-up.

(5) **The kill notices say a wake-up comes.** They now end "Fyr tells you in a [Fyr] message when memory has recovered and it fits; run the command again then. Do other work meanwhile or end your turn." instead of "Run the command again: Fyr admits it once memory has recovered…". The old text was read as "wait for a wake-up" anyway, and now it is true.

Tests: `TestKilledJobWakesItsThreadOnceMemoryHasRecovered` covers kill, still short (waiting, no wake-up), recovery (exactly one wake-up, no longer waiting), and a rerun that is admitted. It fails without the fix. `TestRerunAShortJobIsKilledInsteadOfFrozenAndItsRerunIsAdmittedAgain` now also checks that a rerun queued in the pool gets no second wake-up. `TestEndBeforeOomdKillsTheFrozenWorkFirst` and `TestTickKillsARerunnableFreeze` check that `HoldKilled` is emitted.

Nothing here appears under the owner's typing: the wake-up is a notice to the agent, and the waiting claim is a row state.
