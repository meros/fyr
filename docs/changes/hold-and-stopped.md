# V0.hold-and-stopped: a paused thread is on hold and says who holds it, and Finished holds only threads whose agent said what it delivered

*Amended by V0.workspace-section: a workspace's threads on hold or stopped are in its group, with Resume all there.*

→ SPEC 3.20 (new), 5.12, 5.14, 6.1, 6.2a, 7.4, 13.1 U1. *Amends V0.thread-claims (a thread with no claim left is no longer finished by that alone), V0.ux-inbox-vocabulary-queue (1) (six sections, `g1` to `g6`), V0.delivered, V0.settle-subgroup and V0.189 (what Settle all takes), V0.row-group-code (two more group codes), V0.settle-merge-fixes (4).*

**The cause.** Finished meant "Fyr found nothing this thread waits for". A pause was only words: when a lead's agent, told by the owner to pause, wrote "stop and wait" to a dozen threads, each stopped, had no claim left and went to Finished, one press of Settle all away from being put away. The pause message even armed the settle: a message of another agent to a settled thread arms "settle when done", so a thread that had just been told to wait settled itself when the reply was written.

(1) **On hold is a state of the thread** (`Thread.Hold`: when, by whom, from which thread, why). `thread.hold {why?}` sets it and `thread.resume` ends it, for the owner on both fronts and for an agent. It is the claim `hold`: the thread waits in Moving without you, "On hold by Release lead: the host is short on memory".

(2) **Nothing settles a thread on hold.** Its settle Rules are suspended and resume with it, the agent's `settle_request` is refused, a delivery waits, and a bulk settle (`now`) is refused by the host. The owner's own Settle or Archive of the one thread is their word: it ends the hold.

(3) **The agent's tool is `thread_hold {why, threads?, goal?, resume?}`.** Without threads it is this thread; `goal: true` is every other open thread of the goal. An agent reaches its own thread, the threads it started and those of its goal. A working agent is told at its next tool call to stop, commit and start nothing; an idle one is not woken for a hold, unless a task or a queued job of its own still has to stop. Resume wakes the agent, also when another thread's agent resumed it. Each thread resumes on its own, so a lead can let them go one at a time.

(4) **Who ends a hold.** The owner ends any. The owner's hold ends only by the owner, and a thread cannot end the hold another thread put on it. The owner's message to a thread on hold is a go and ends it; a message from another thread or from Fyr is not.

(5) **Finished needs the agent's word.** With no claim left, a thread whose agent reported a delivery (`settle_request`, `settle: true`) is Finished. Any other is **Stopped**: the host sends section `seen` with the group `stopped`, so an older client keeps showing it in Finished and an older host changes nothing. Stopped is a section of its own between Your move and Finished, on both fronts, unread rows first.

(6) **Fyr asks once.** When a run ends with nothing left and another thread's agent was the last to write, no one may be reading: the agent gets one notice that names the four ways to say what it waits for (`settle_request`, `thread_hold`, `watch`, `ask`). Once, until the owner writes. When the owner wrote last, the reply is theirs to read and nothing is asked.

(7) **What the bulk presses take.** Settle all on Finished takes delivered threads, as its section holds no other. `⇧E` on a row of Stopped settles nothing and says how many it kept, Select all on the phone does not pick stopped or held rows, and no bulk settle takes a thread on hold. Rows the owner picks one by one in Stopped settle: that is their explicit choice.

(8) **The group.** In Moving, what is on hold goes last, one line per holder ("On hold by Release lead · 12 threads") with **Resume all**. The row under it says only why. The home page does not count them as moving. The row's menu and the phone's sheet have Put on hold and Resume.

**While the owner types.** A thread that goes on hold, stops or resumes moves its row as any change of state does; nothing takes the focus, opens or changes what a key does. The digits after `g` move by one from Finished on, as the sections did.

Tests: `TestHoldKeepsAThreadFromSettling`, `TestWhoEndsAHold`, `TestHoldBringsBackASettledThread`, `TestHoldReach`, `TestFinishedNeedsADelivery`, `TestStopAskOnce`, the rows `hold` and `stop.ask` of `TestNoticeRules`, `TestThreadHoldTool`, `web/test/hold.test.ts`, the layout section `V0.hold-and-stopped`.
