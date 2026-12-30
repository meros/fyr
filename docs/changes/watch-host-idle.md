# V0.watch-host-idle: a watch waits for the computer to be calm

→ amends SPEC 7.2 (a new Condition kind) and the agent's watches in 7.1.

**Situation.** An owner runs a loop of the kind "when the computer is unloaded, pick the next most important issue, fix it to merge, then repeat". The watch had times, quota resets, the thread's own idleness and change conditions, but nothing about the host's load. So each such thread wrote its own check: a background Bash that sampled the load for up to an hour. Three threads did so on one day, and each went wrong in its own way: Fyr's quiet-wait check woke them because the sampling used almost no CPU; a check that ran out without a calm spell woke the agent only to start the same wait again; the load average lags, one check counted waiting for the disk as idle, another read the wrong column of `/proc/stat`; and threads that wait apart all start at the same calm moment.

**Rule.**

1. **`{kind: "hostIdle", ms}`** is a Condition the agent may arm with `watch` (`ms` from 30 s to 24 h), alone or inside `any`/`all` (with `at` as a fallback, for example). It is anchored: it is true once the host has granted this thread a calm spell of at least `ms` after the Rule was armed.
2. **What calm means** (`guard.HostCalm`, over the signals admission already reads): no heavy job runs, is paused or waits in the queue; under 25 % of the cores are busy (`/proc/stat`, with iowait counted neither busy nor idle; the 1-minute load per core where there is no `/proc/stat`); CPU pressure and the host's io pressure under 10 %; the slowdown probe under 1.3×; no memory stall above `ok`, the agents' headroom at least 30 %, their swap not full. A host with neither a CPU share nor the probe is never calm.
3. **One thread at a time.** On each tick the engine measures since when the host is calm. When that is as long as the longest-waiting thread's watch asks, it sends that one thread the Input `host.calm` (stored as `t.hostCalm`), and its watch fires. The spell then starts again, and no second grant comes within 3 minutes, so the work the first thread starts shows in the signals before the next is woken.
4. **Restart.** The watch is a Rule on the thread and survives a restart; the spell is measured again from the restart. Like the other watches (not the wake-ups), it waits while the thread is settled.
5. **The owner sees it** on the thread as "waiting for the computer to be calm for 90 s".
6. **The agent is told.** The watch tool's description names the kind, and the agent's instructions say to use it for work meant for an idle computer and never to sample the load in a background loop.

*Tests:* `internal/guard` `TestHostCalm`; `internal/hostload` `TestReadCPUTimesLeavesIOWaitOut`; `internal/core` `TestHostIdleWatch`; `internal/engine` `TestHostCalmWakesOneThreadAtATime`.

*Amended by V0.calm-line: a watch may say what the calm is for, `for: "start"`; settled threads and threads on hold leave the line; the order and the reasons are in `internal/calmline`.*
