# V0.restart-frozen-job: the guard sees a thread's job and undeclared work in every scope of the thread, so a restart never leaves them frozen with nobody to wake them

→ SPEC 8.3 (the guard's freeze and thaw), V0.151 (1) and (3), V0.188 (3).

**Why.** In the scope layout a thread's processes live in `fyr-agent-<thread>.scope`. A restart (the owner's Restart, or the watchdog's) starts the new CLI in the next free scope, `fyr-agent-<thread>.1.scope`, while the old scope lives on as long as a process is in it. The guard reached a thread's job only through the thread's newest scope. A job the guard had frozen before the restart stayed in the old scope's `job/`: the guard found no `job/` in the new scope, logged "its processes are gone", dropped the freeze and wrote `cgroup.freeze 0` to nothing. The job's processes stayed frozen for good, and the new agent waited on processes that could not run.

1. **Every scope.** A thread's job cgroups are the `job/` of every scope of the thread (and of its legacy cgroup from before the scope layout), the newest first; its undeclared-work cgroups the same with `undeclared/`. To the guard they are one job.
2. **Gone means empty everywhere.** The job (or the undeclared work) is gone only when each of its cgroups holds no process or is gone.
3. **Freeze, thaw, kill, end.** A freeze, a thaw, a kill (`cgroup.kill`), a slot's end, the move to swap of frozen work and the service check (decision 0036 (D)) act on each of them. The time frozen is the longest of their `frozen_usec`.
4. **New work.** A heavy command's processes are still moved only into the newest scope's `job/` (a move between two delegated scopes is not allowed, and the old `job/` may be frozen).

*Tests:* `internal/cgroup` (`TestRestartedThreadsFrozenJobIsSeenAndThawed`, `TestRestartedThreadsFrozenUndeclaredWorkIsSeenAndThawed`).
