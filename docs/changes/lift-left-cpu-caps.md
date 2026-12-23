# V0.lift-left-cpu-caps: fyrd lifts the CPU caps an older fyrd left on job groups when it starts

→ V0.job-cpu-uncapped (1). No rule change.

**Why.** V0.job-cpu-uncapped writes `cpu.max` = `max` when fyrd sizes a job, and said that this also lifts a cap an older fyrd left. But a new fyrd starts with no sized jobs: it sizes a job only when a heavy command moves into the thread's `job/`, and its resize goes over the jobs it sized. On a laptop, after the update to that build, four job groups from before the restart kept caps of one and two cores, and no `guard: job limit` line followed the start. A cap stayed as long as its cgroup lived.

1. **At start.** Next to the thaw of what the last fyrd left frozen (V0.thaw-at-start), fyrd reads `cpu.max` of every thread's `job/`, `undeclared/` and `undeclared/u*/` (all scopes, both layouts) and writes `max` where it holds a cap. It logs one line per lift: `guard: job limit lifted job/ thread=… cpu=max was=2cores reason="left by the last fyrd"`. A cgroup already at `max` is left alone.
2. **Only at start.** A cap can come only from an older fyrd, so once is enough.

*Tests:* `internal/cgroup` (`TestLiftAtStartLiftsTheCPUCapsAnOlderFyrdLeft`).
