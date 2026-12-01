# V0.sweep-package: the temp and worktree sweep lives in internal/sweep, its clock in a tested Sweeper

→ amends V0.176 (3), V0.worktree-sweep, V0.mac-load-parity. No rule changes: what is removed, listed or made again, and when, stays the same.

Why: the sweep of CLI scratch folders, layout browser profiles and git worktrees sat in `internal/cgroup` though it uses no cgroup code, and its lifecycle (the start delay, the minute's tick, the worktrees on every tenth tick) was written inline in fyrd with no test.

1. `internal/sweep` holds `Temps`, `Temp`, `TempThread`, `Removed`, `Cmdlines` and `Cwds` and their tests, moved as they were; the safety rules for removing a worktree are unchanged. `lsof` for `Cwds` keeps its 10 s bound (`lsofTimeout`, as `cgroup.PSTimeout`).
2. `sweep.Sweeper` runs the leftover tick and the sweep: nothing before `Start` (2 min, so adopted CLIs are never leftovers), not even a sweep asked for at a run's end or a settle (`Now`); then the leftovers and the temp files at once and every `Every` (`cgroup.LeftoverTick`), and the worktrees on the first tick and every `WorktreesEvery`-th (10) after, in their own goroutine. Its clock and goroutine are injectable, and its test drives them by hand with no wall-time wait.
3. fyrd keeps only the mapping of its fields to the leftover tracker and the sweep.
