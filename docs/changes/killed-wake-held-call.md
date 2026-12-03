# V0.killed-wake-held-call: a killed heavy job's wake survives the thread's next heavy command

→ Amends V0.killed-job-wake, V0.heavy-hold-in-call, V0.gate-pool-one-turn. On 3 Dec the guard ended a thread's `yarn check` before systemd-oomd could. The kill notice said "Fyr tells you in a [Fyr] message when memory has recovered and it fits", and the thread was put on the gate's hold for that wake (V0.killed-job-wake). Four seconds later the agent ran another heavy command. The gate held it in its tool call. That hold overwrote the killed job's record, because the gate took any held command of the thread for the killed job's rerun. Eight minutes later the gate's release went to that call. The call ran, and the release's wake was dropped because a held call had taken it. The agent then ended its turn and waited for a message that no code would send, until the owner asked why it was stuck. Later its rerun of `yarn check` waited 6 min in the queue. So memory had recovered, but nobody told the agent.

The record was lost in four places, and each now keeps it:

(1) **The gate's hold.** A held command clears the killed job's wake only when it is that job's rerun: the same class, the rerunnable class the command matches, or a killed command line that contains the class (a class with a space, so `d=` never counts). Any other command keeps the wake owed. The hold still names the held command.

(2) **The pool path.** A command that the gate passes on to the pool drops the owed wake only when it is the rerun, by the same rule.

(3) **The release and the grant.** When the gate releases a thread that still owes a killed job's wake, a call held meanwhile is signalled and runs. The wake is sent anyway: "Memory has recovered on this host: run the heavy job Fyr killed (`…`) again if you still need it." It goes to the main agent, which the kill notice told. When the pool's grant for another command takes the thread off the gate's hold while memory is fine, that grant sends the same wake. (4) **The release's pool step.** A released thread whose command would queue in the pool is put there, and the pool's grant is its one wake (V0.gate-pool-one-turn). When the thread was held for a killed job and another command already waits in its call, that grant would go to the call, and the killed job's wake would be lost again. So the release skips the pool step for such a thread. It signals the call, which asks the pool itself, and it sends the killed job's wake.

The wake is a `Wake` notice, so it starts a turn once the current one ends, or at once in an idle thread.

**Audit of the other promised wakes.** The heavy queue's refusals ("…when it is admitted", "…when it is its turn", "…when memory has recovered") are paid by the pool's grant and the gate's release. A held call that hits its cap or is ended keeps its place, and the wake is owed (`oweWake`). Quota resets (V0.quota-reset-wake) and `watch` notes (`Urgency: Wake`, budgeted, delivered at `FreeAt`) wake through the same feed. One text promised a message that did not wake. "Your heavy job stays frozen past 10 min … It resumes when the stall eases; Fyr tells you then" was followed only by a `Next` notice. It now says that the job's own end reports its result and that no other message comes.

Tests: `TestKilledJobWakeSurvivesAnotherHeldCommand` (cases gate and pool) kills a job, holds another command of the same thread in its call while memory is short, and lets memory recover. It checks that the held call runs and that exactly one `Wake` notice names the killed job. It fails without the fix. `TestKilledJobWakesItsThreadOnceMemoryHasRecovered` still checks that the rerun itself gets no second wake.

Nothing here appears under the owner's typing: the wake is a notice to the agent.
