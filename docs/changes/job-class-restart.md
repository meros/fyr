# V0.job-class-restart: a heavy job holding a slot keeps its class, memory limit and cost attribution across a fyrd restart

→ #543, V0.persist-runtime-state, V0.142, V0.job-limits.

(1) **The cause.** `Jobs.seen` and `Jobs.seenAt` mapped a thread to the class of its newest heavy command in memory only. A slot hold itself survives a `fyrd` restart in KV (`slots`), so after a restart `Jobs.ClassOf` fell back to the slot's kind for a thread still holding a slot, `Jobs.SizeOf` returned no memory limit, and the finished hold's cost was learned under the slot's kind instead of the command's class.

(2) **What is kept.** `Jobs.seen` and `Jobs.seenAt` are persisted in KV under `slot-seen` (thread → `{class, at}`), following `V0.persist-runtime-state`:
- `Jobs.Saw` writes the updated map to `slot-seen` outside `Jobs.mu` (ordered by `saveMu`).
- `Jobs.load` restores entries younger than `seenFor` (30 min) and drops expired ones; `Jobs.ClassOf` ensures `load` has run before reading `seen`.
- `Jobs.tick` refreshes `seenAt` for a live holder once its stamp reaches half of `seenFor`, so a job holding a slot longer than 30 min still keeps its class across a restart, and saves again when it refreshes a holder or prunes an expired non-holder.
- `wireHeavy` primes `Jobs.RefreshProjects` for restored slot owners at startup, and `Sampler.Tick` refreshes project names before `JobGroups.Tick` sizes held jobs.

(3) **Tests.** `internal/cgroup/persist_test.go`: `TestJobClassSurvivesRestart` (class, `SizeOf` memory limit, long-hold survival past `seenFor`, cost attribution on release, and pruning of expired entries past `seenFor`).
