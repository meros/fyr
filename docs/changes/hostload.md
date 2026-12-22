# V0.hostload: the load Sampler and the guard's Mechanism live in internal/hostload; internal/cgroup keeps the mechanism

No rule change. A move; no behaviour change. *Amended by V0.darwin-gate: the darwin files export the names too.*

(1) **internal/hostload** holds what reads the host's load and what composes the mechanism for the guard: the `Sampler` and the `Load` that `GET /api/load` answers (`load.go`), its per-thread history (`history.go`) and processes (`procs.go`), the pressure signals it reads each tick (`signals.go`), `CPUPressureNow` (`slowdown.go`), the agents' own limits (`ownlimit.go`), the undeclared-work side (`undeclared_sampler.go`), `Mechanism` and `ProcMechanism` (`mechanism.go`) and `JobHints` (`jobhints.go`). The JSON of `GET /api/load` is the same.

(2) **internal/cgroup** keeps the cgroup tree, the job groups, the process stops, the job tracker, leftovers and services. `Control` (what the sampler and the guard's wiring ask of job control) stays in cgroup, in `control.go`. The readers hostload uses are exported: `ReadPSI` and `PSI`, `ReadKey`, `ReadValue`, `ReadRSS`, `ReadCgroup` and `Reading`, `OpenPeak`, `Meminfo`, `Capacity`, `SwapFull`, `StallLevel`, `HostMemory`, `HostLoadavg`, `Pids`, `ShortName`, `ScopeThread`, `RootGrace`, `UnsafeChars`, `Tree.ThreadDir`, `Tree.ThreadCgroups` and `ThreadCg`, `Tree.UnitStall`, `Tree.NoteOomd`, `ProcTable.RootsWith`, `Jobs.Tick`, `Jobs.Mark`, `Jobs.CostTable`. `Jobs.HoldLock` lets the lock-order test hold the tracker's lock from hostload, as it held `j.mu` before. Three small number helpers (`round2`, `clamp01`, `cut`) are copied into hostload rather than exported.

(3) The guard's layering test holds hostload to the same rule as cgroup: it imports no policy (`slots`, `heavy`, `engine`, `guard`).

(4) The tests that drive the Sampler, the Mechanism or `JobHints` move with them to `internal/hostload` (their bodies unchanged but for the `cgroup.` qualifier); the shared test helpers are copied. The rest stay in `internal/cgroup`.

This is the first step of taking `internal/cgroup` down to the cgroup mechanism: with the Sampler out, the job tracker, leftovers and services can move to packages of their own.
