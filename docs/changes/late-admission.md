# V0.late-admission: flagged heavy work takes a free share after the fact, so the guard stops treating it as unadmitted work to freeze first; a runner's worker hint reads only the commands a line runs

→ Amends V0.164 (2) and (7) (an episode ends when the thread is admitted; flagged work is frozen before any job that asked), V0.heavy-queue (1) (a `running` entry can be late), V0.job-limits (the worker hint). Builds on V0.heavy-detection (the class of work behind a script or a make target) and V0.freeze-controller (`heavy.Calls`, what each agent ran).

Some heavy work never goes through the gate. Its command matched no pattern when it started, or the agent started it some other way. The detector flags it once its processes stay over the thresholds. Before this change it then stayed unadmitted work until it ended. Its use counted against the host, but it held no share, and when memory ran short the guard froze it before any job that had asked, even when the host had had room for it all along. V0.heavy-detection makes the gate catch more of this work up front. This change handles the rest: once the work is flagged, it is admitted if it fits.

(1) **The class of flagged work.** On each sampler tick, outside every lock, each flagged episode is named once by `heavy.Calls.Class`. The source, in order:
- the agent's command behind it (`Calls.Cause`), matched as the gate would match it in the shell's folder (`Matcher.MatchIn`, so `yarn smoke` whose script runs Playwright is `yarn smoke`);
- else the process command, matched against the patterns;
- else the class `Suggest` would learn from either, unescaped, as `Calls.Repeat` names it.

An episode without a class is asked again on the next tick. `resource.Undeclared` carries the result as `class` (shown in `GET /api/load`) and `Needle`, the text the job's processes are found by (not sent to the front).

(2) **Admitted late.** Each sweep, before the guard's tick reads the pool, `Engine.admitLate` tries flagged work that has a class. It uses `Slots.TryAcquire(thread, heavy.KindOf(class))`:
- it takes a share only when the pool's admission lets the job start now;
- it never queues the work, because the work already runs;
- it never jumps the queue: `TryAcquire` refuses while anyone waits.

It is skipped while memory is short, for work the guard froze or that is paused, for a thread whose command waits at the gate or for a rerun, and for a service.

A late hold is the gate's admission in every other respect:
- `heavyClass` and `heavyGranted` record the class;
- the thread is marked background (`heavyBg`), so no tool call carries the hold and the sweep gives it back when its CPU ends;
- the job records see the class (`Jobs.Saw`);
- the job's cgroup finds its processes by the needle (`JobGroups.Seen`, `ProcStops.Seen`).

No baseline is taken, because the work already runs. On its next reading the detector ends the episode, since the thread is admitted (V0.164 (2)). The episode is kept and teaches its command as before.

(3) **Not frozen first.** The guard's undeclared freeze (`freezeUndeclared`) passes over a flagged thread that holds a share. This covers a late hold, and also a hold the gate granted since the detector's last reading. Such work is an admitted job, and the jobs' freeze decides it by its growth like any other job. Work that found no room stays unadmitted and is still the first to freeze, as V0.164 (7) says.

(4) **Shown.** An `unadmitted` entry names the flagged work's class when one is known, else its command. `resource.QueueEntry` gets `late` on a `running` entry whose hold (by its `Since`) was taken late. A later hold of the same thread, granted at the gate or from the queue, is not late. The fronts share `entryText`, so the row, the thread header's card and the host's queue on desktop and phone all say "Running, admitted late · yarn smoke · 0:40". Nothing appears by itself in a way that takes focus: the line changes in place on the next load poll, the agent gets no message and is not woken, and nothing opens.

(5) **The worker hint reads commands, not text.** `heavy.WorkerHint` looked for `turbo` and `playwright test` anywhere in the Bash text, quoted text and heredocs included. A commit whose heredoc message mentioned "turbo 6" got the `--concurrency` hint. It now reads each command the line runs (`segments`, as `Match` does, after the message arguments are blanked) and asks that the runner be the command's program (`npx`, `yarn`, `pnpm [exec]` or `bunx` before it is allowed).

Tests: `internal/engine/latejoin_test.go`, `internal/guard/tick_test.go` (`TestTickNeverFreezesAdmittedFlaggedWorkFirst`), `internal/cgroup/undeclared_class_test.go`, `internal/heavy/calls_class_test.go`, `internal/heavy/hint_test.go`, `web/test/heavy-queue.test.ts`.
