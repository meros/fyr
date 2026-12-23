# V0.guard-component: the heavy gate, the memory guard, the slots, subagent admission and reruns are one component, the engine's Guard

*Amended by V0.engine-state-extract: `rootrun.Root` and `MergeTrain` follow the same component pattern, and `TestEngineFieldAndMethodCeilings` ratchets `Engine`'s size.*

→ amends V0.engine-loadrt and V0.182 in where code lives, not in what it does. No rule change.

Why: the load state was already one struct (`loadRT`), but its about 90 methods were still methods of `Engine`, so any of them could reach any of the engine's state, and nothing showed what the guard needs from the engine.

1. `Guard` (`internal/engine/guard.go`) is that state, its methods and what only it uses: the dependency groups `SlotDeps`, `UndeclaredDeps` and `RerunDeps`, and the settings `Slots`, `HeavyHoldCap`, `SubagentLive` and `Logf`. The methods moved from `Engine` to `Guard` as they were; the logic did not change. The files are `freezeguard.go`, `guardlog.go`, `heavygate.go`, `heavyhold.go`, `heavyqueue.go`, `latejoin.go`, `rerun.go`, `rotate.go`, `slots.go`, `subagent_admission.go` and `undeclared.go`.
2. The guard reaches the engine only through `guardHost`: the clock, `Apply`, the thread records (`threadLocked`, `threadsLocked`, `coldLocked`, read with the core lock held), `known`, `Thread`, `Running`, `ProjectRank`, the owner's freeze (`allFrozen`), the host's name and the invariant checks. It keeps its state in the host's kv store through `guardKV`.
3. The engine embeds `*Guard`, so the host's wiring and the tests still set `e.SlotDeps`, `e.Slots` and call `e.HeavyAdmit`. `TestGuardFieldsAreNotShadowed` fails when an `Engine` field takes the name of a `Guard` field, which would hide it without a word.
4. The core lock is still not split (V0.engine-loadrt (2)): the guard holds it as `engineMu`, a pointer to `Engine.mu`. The order of the guard's locks (guardMu, then engineMu, heavyMu never nested with engineMu, the pool's lock under heavyMu) is written in `guard.go`. `TestGuardLocksDoNotDeadlock` (`lockorder_test.go`) runs every entry point of the guard at once beside the engine's tick and fails on a hang. The order was checked over the whole engine test suite with both locks instrumented: no nesting of heavyMu and engineMu either way.
5. The quiet waits (`quietwait.go`, V0.195) read thread records, not load: their state moved from the load struct to `Engine`.
