# V0.engine-loadrt: the engine's load state is one struct, loadRT, beside the thread maps under the same lock

*Amended by V0.guard-component: the load state and its methods are the component `Guard`, which the engine embeds; the core lock is still shared.*

→ amends V0.147 (the core lock) and V0.182 (the dependency groups) in where code lives, not in what it does. Behaviour does not change.

Why: `Engine` had about 100 fields, and about 30 of them were the state of the heavy gate, the memory guard, the slots, subagent admission, reruns and quiet waits (`heavygate.go`, `heavyhold.go`, `heavyqueue.go`, `freezeguard.go`, `guardlog.go`, `slots.go`, `subagent_admission.go`, `rerun.go`, `quietwait.go`). They were mixed in with the thread maps, so it was hard to see which state belongs to load and which lock guards each field.

1. That state is now `loadRT` (`internal/engine/loadrt.go`), held as `e.load`, the way `invariants` (`e.inv`) and `probes` (`e.probes`) already were. Each field keeps its lock note: `under mu` (the engine's core lock) or `under heavyMu`, which moved with the state.
2. The core lock is not split. The fields marked `under mu` stay under `e.mu`, which they share with the thread maps by design: the guard's tick reads both in one step, and two locks taken in turn are how the #206 deadlock happened.
3. The exported settings (`HeavyHoldCap`, `SubagentLive`, `Slots`, `Kept`) and the dependency groups stay on `Engine`, where the host's wiring and the tests set them.
4. The load tests' engines share one base: `poolEngine` (a bare engine with a pool on its clock), `runningThreads` and `cgroupSignals`. `heavyEngine`, `undEngine`, `slotEngine` and `gatePoolEngine` are built on them instead of each repeating it.
