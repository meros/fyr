# V0.cgroup-leaves: the job tracker, leftovers and services live in packages of their own

No rule change. A move; no behaviour change.

With the load Sampler in `internal/hostload` (V0.hostload), three parts of `internal/cgroup` that are not the cgroup mechanism move out:

(1) **internal/jobs**: the job tracker (`Jobs`, `JobRecord`, `JobClass`, `JobsView`, the per-command measure in `ownrun.go`, `MeterTree`). The reader it measures with, `cgroup.Reading` and `ReadCgroup` and `OpenPeak`, stays in cgroup (`reading.go`), and `Reading`'s stall fields are exported.

(2) **internal/leftovers**: the leftover tracker (`Leftovers`, `Leftover`, `Keep`, `ScanLeftovers`, the ports a thread listens on, `ShortName`). `cgroup.Tree` exports `Logf`, the field the tracker logs through.

(3) **internal/services**: a thread's services (`Services`, `Service`, `Docker`, `ComposeProject`). `cgroup.ProcRow` and its `PPID` and `RSS` are exported for it.

`internal/cgroup` keeps the tree, the job groups (freeze, thaw, kill, limits, rotation, oomd), the process stops for hosts without cgroups, the pressure triggers and the readers. Each new package imports cgroup, never the reverse; the guard's layering test holds them to cgroup's rule (no `slots`, `heavy`, `engine` or `guard`). The tests move with what they test; shared test helpers are copied, and those no package uses any more are dropped.
