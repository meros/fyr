# V0.instant-gate-hold: tiny/instant learned commands are not held behind recovery draining or mild memory short, and drop unwarranted hardening

→ V0.admission-blips (5), V0.guard-wake (E1), V0.gate-release-paced, V0.undeclared-hard-learn, V0.freeze-controller. *Amends the memory gate's hold (`guard.GateHolds`, `Engine.gateHold`), undeclared hard-learning (`heavy.Book`), and undeclared cause attribution (`heavy.Calls.Cause`).*

(1) **What happened.** After `V0.admission-blips` deployed on host-a, tiny CLI helper scripts (`local-mark review` with walls `[0.3, 2.89, 0.69]` s and 35 MB peak; `acme-board move` with 0.01 cores demand and 29 MB peak) were still held at the memory gate during recovery draining: 14 holds in 24 h (5 after `V0.admission-blips`), blocking agents from posting reviews and board updates and waking a finished thread afterwards. In addition, `acme-board move` was promoted to `Hard: true` on another process's undeclared cgroup memory spike.

(2) **The causes.**
- `Engine.gateHold` (`internal/engine/heavygate.go`) runs before the slot pool's `DecideWith` and called `guard.GateHolds(true, holds, h.Priority, soft)` during both memory short and recovery draining (`len(gateHeld) > 0`), holding every learned (`soft`) command without checking whether the class's measured runs are instant or tiny-memory. In addition, `Jobs.Qualify` read a project map that only refreshed slots already held or queued, so a thread's first call before a tick missed its project-qualified `slot-costs` entry.
- `Calls.Cause` (`internal/heavy/calls.go`) picked the newest non-trivial command run within the window without checking whether a short foreground command had already finished before the episode was flagged (or ran briefly while a longer command was active), attributing a peer process's memory spike in the same thread's cgroup to the tiny helper. `Book.Saw` (`internal/heavy/book.go`) then permanently set `Hard: true` with no check against measured runs and no demotion path.

(3) **Tiny-memory classes (`resource.Learned.TinyMemory`).** A class proves tiny memory on a host when either:
- it is `Instant` (`V0.admission-blips (5)`: at least 1 run, every kept wall at most 10 s, demand and peak at most 2 % of the host), or
- it has at least `LearnRuns` (3) measured runs whose peak is at most `MinShare` (2 %) of the host's memory.

`Jobs.Saw` caches the thread's project outside the job lock so `Qualify` and `ClassOf` resolve `"Project: class"` immediately on the command's first call.

(4) **Memory gate (`guard.GateHolds`, `guard.InstantBlocked`, `Engine.gateHold`).** A tiny-memory class (that is not a killed job's rerun):
- is never held during recovery draining (`!short && draining`), so it never queues behind the one-at-a-time heavy recovery pace;
- while memory is short (`short`), is held only under the extreme conditions of `V0.admission-blips (5)` (`guard.InstantBlocked`: a critical stall, near oomd's limit, or headroom under reserve with a full swap);
- running on a thread that already has a heavy command held at the gate does not clear that heavy command's visible `GateHold` status.

Real heavy and unmeasured classes keep full memory-short holding and one-at-a-time recovery pacing.

(5) **Hard-learning and demotion (`heavy.Book`, `learn.Costs`, `cgroup.Jobs`).**
- `Costs.TinyMemory` reports true when a class has at least one learned entry (unqualified or under any `"Project: class"` prefix) and every such entry satisfies `Learned.TinyMemory`.
- `Book.Saw` does not harden a learned class (nor learn a new one as hard) when `TinyMemory` is true.
- `Book.DemoteTiny` demotes learned `Hard: true` classes whose `TinyMemory` is true back to soft (`Hard: false`), saving and reloading the matcher. `Book.Load` runs it on startup so unwarranted hardening drops on upgrade; `Jobs.OnLearn` runs it for each class whose finished run just updated `slot-costs`. Owner-added patterns (`!Learned`) and classes with non-tiny runs in any project are never demoted.

(6) **Cause attribution (`heavy.Calls`).** `Calls` records each admitted Bash call's tool-use ID, whether it is background/detached, and when it finishes (`NoteCall`, `Done`), and notes the call once admitted (`Deny == ""`) so a denied or held command's wait time is not counted as run time. `Calls.Cause` prefers non-trivial commands that are background/detached, still running, or ran longer than `InstantWall` (10 s). A finished non-detached foreground command that lasted at most `InstantWall` is never blamed when it exited before `start` or started after `start`; when no other command fits, `Cause` returns `""` so the caller uses the heaviest root process (`ep.Command`).

Tests: `internal/guard/sweep_test.go`, `internal/engine/instant_gate_test.go`, `internal/learn/costs_instant_test.go`, `internal/heavy/instant_hard_learn_test.go`.
