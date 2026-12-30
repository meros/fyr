# V0.restart-feed: a wake that the restart queues reaches the agent

→ V0.gate-hold-restart, V0.thread-invariants, V0.6. *Amended by V0.shutdown-feed: a wake the last host left in the queue is delivered too, not only one the restart queues.*

(1) **The cause.** `Engine.Load` repairs each thread with a `host.restarted` reduce. Since V0.gate-hold-restart that reduce queues a waking [Fyr] line for a thread the gate held, and the reduce returns `agent.feed` to deliver it. Load dropped every effect its reduces returned: the agents are not wired that early, and the durable effects are stored with the reduce and run by `ResumeEffects` anyway. The `agent.feed` is not durable, so it was lost. The notice stayed in the queue, the row read Finished, and no turn started until something else woke the thread. The invariant `thread-waking-feed-stalled` caught it 2 minutes after a restart on host-a.

(2) **The repair.** Load keeps the effects of its restart reduces that are not durable, per thread, and `ResumeEffects`, which runs once the agent manager is set, starts them. The durable ones still run once, from the store, as before.

(3) **Behaviour while the owner types.** Nothing new appears on the owner's screen: the wake starts the thread's turn, as the restart's [Fyr] line already meant to.
