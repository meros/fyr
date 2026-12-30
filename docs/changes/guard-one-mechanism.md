# V0.guard-one-mechanism: the engine reaches the host through one guard.Mechanism; nothing the guard decides changes

→ V0.guard-finish (5), V0.guard-mechanism (3), V0.guard-component, #626, #458. *Amends V0.guard-finish (5): what it left is done.*

No rule change. The load simulation's table and the guard log of every scenario are the same before and after.

(1) **One value.** `Guard.Mech` is the host. fyrd sets it to `hostload.Mechanism` (the cgroup tree) or `hostload.ProcMechanism` (the process table). `guard.Mechanism` is the controls it had, plus two parts: `Work` (the flags, a thread's memory, whether frozen work ended, how long it was frozen) and `Parts` (the turns), which was an interface of its own before. `SlotDeps`, `UndeclaredDeps` and `RerunDeps` are gone.

(2) **What was not the host's.** Two groups keep it, named for what it is: `JobDeps` (what Fyr measured of a job and what admission predicts) and `ClassDeps` (the classes of heavy work and the owner's commands that change them). The host's thresholds and the budget controller are fields of `Guard`.

| Was | Is now |
|---|---|
| `SlotSignals`, `SlotFreeze`, `SlotThaw` | `Mech.Sample`, `Freeze`, `Thaw` |
| `UndeclaredFreeze`, `UndeclaredThaw`, `JobKill` | `Mech.FreezeUndeclared`, `ThawUndeclared`, `Kill` |
| `Undeclared`, `UndeclaredFlagNow` | `Mech.Flags`, `FlagNow` |
| `SlotMem`, `FrozenUsec` | `Mech.Mem`, `FrozenUsec` |
| `SlotEmpty`, `UndeclaredEmpty` | `Mech.Empty(thread, undeclared)` |
| `UndeclaredRootsMem`, `UndeclaredUnits`, `UndeclaredRotate`, `UndeclaredFaults` | `Mech.RootsMem`, `Units`, `Rotate`, `Faults` |
| `SlotActive`, `SlotGrowth`, `SlotOver`, `SlotClassNeed`, `SlotClassTiny`, `SlotBaseline`, `RerunWall`, `RerunRaise`, `LateAdmitted`, `GuardService`, `JobElsewhere` | `JobDeps`, same names |
| `HeavySoft`, `HeavyRefused`, `HeavyRemove`, `JobReset`, `ServicePatterns`, `UndeclaredSettings`, `RerunMatch`, `RerunSet` | `ClassDeps`, same names |
| `SlotPolicy`, `SlotAIMD` | `Guard`, same names |

(3) **What a host cannot do.** A nil function meant "this host cannot". fyrd always set all of the host's functions together, so now there is one case: no `Mech`, and the guard does nothing. A host with one answers for each question: without cgroups `FrozenUsec` is unknown and `Faults` is 0, as before.

(4) **Locks.** Each call is made where it was, without the engine's lock. `guardDeps` checks every method of `Mech` as it checks the functions, and a full run of the engine's tests fails when no guarded test reaches one of them.

Tests: `internal/engine/fakemech_test.go` (the fake host every engine test shares, and that it reports each call), `TestGuardWithoutAMechanismDoesNothing`, `TestProcMechanismSaysWhatAHostWithoutCgroupsCannot`; the load simulation, unchanged.
