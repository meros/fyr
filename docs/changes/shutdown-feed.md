# V0.shutdown-feed: a wake queued while Fyr shuts down reaches the agent after the restart

→ 5.14, V0.restart-feed, V0.gate-hold-restart, V0.thread-invariants.

(1) **The cause.** The owner ran an agent's Run card, and Fyr restarted while the command ran. The stopping host waits for its scripts, so the command's result landed and queued a waking [Fyr] line, but the effect runner was already closed and the `agent.feed` that delivers the line was dropped. That effect is not durable. The agent manager leaves notices queued at shutdown "for the next fyrd", but the next host fed a thread only when its restart repair queued a new wake (V0.restart-feed), never for one already in the queue. No later restart helped either: the thread read Finished with its result undelivered, for 15 hours on host-a. The invariant `thread-waking-feed-stalled` caught it.

(2) **The repair.** The restart reduce of an idle thread returns `agent.feed` when its queue holds a notice that may wake it now, whoever queued it. `ResumeEffects` starts it once the agents are wired, as in V0.restart-feed. Threads already stuck this way are delivered at the first start with this version.

(3) **What does not change.** A settled or archived thread, one in a handover, one that waits for its quota, and a notice over the wake budget are not woken. A thread whose run died with its process, at the stop or at the restart, waits for the owner's Retry, as in V0.gate-hold-restart (2); what was queued before it died goes out with its next turn, and a wake queued after that is delivered.

(4) **Behaviour while the owner types.** Nothing new appears by itself: the thread starts the turn that the result was to start.
