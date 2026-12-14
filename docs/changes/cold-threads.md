# V0.cold-threads: fyrd keeps a thread settled more than 7 days ago as its row only

→ V0.cold-threads-engine (the mechanism, off until now), V0.cold-threads-client (the client's half), V0.engine-fewer-copies, V0.front-raw-threads. *Amends SPEC 3 (Lifecycle: the new Cold bullet).*

(1) **Why.** On one host with 1,639 threads, almost all settled, every thread was held whole in the engine and in the front, and sent whole to every client. The owner chose to keep a thread that has been settled more than 7 days ago as its row only, and to load it from disk when it is opened or acted on.

(2) **What.** fyrd sets `Engine.ColdAfter` to 7 days (`cmd/fyrd/timings.go`, `coldAfter`), before `Load`, so the pass at the end of Load makes the first threads cold. After that the pass runs at most hourly from the tick. SPEC 3 gets the Cold bullet, which states the rule.

(3) **Measured** on a snapshot of that host's store, loaded by the engine with slimming off and on:

| | off | 7 days |
|---|---|---|
| threads kept whole | 1,639 | 701 |
| the engine's records | 28.8 MB | 19.1 MB |
| `/api/state` (what the front holds, and what a client syncs) | 20.1 MB | 13.1 MB |
| Load | 0.87 s | 0.91 s |

Most of the threads that stay whole were settled within the 7 days (454); 87 were updated in that time, 27 have a change in flight and 12 are awake. With 3 days the records would be 15.2 MB and the state 10.2 MB.

(4) **The first restart.** The restart repair marks a landed change that is not yet done as done at Load, so a thread with such a change goes cold one window later.

No test beyond V0.cold-threads-engine's: this change only sets the value.
