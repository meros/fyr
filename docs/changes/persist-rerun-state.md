# V0.persist-rerun-state: a killed job's rerun wait and pending peak raise outlive a restart of fyrd

→ #542, V0.persist-runtime-state, V0.survive-update, V0.rerun-classes, V0.admission-memory, decision 0036 (F).

(1) **The cause.** Next to `engine.rerunKills` (persisted since V0.persist-runtime-state), two pieces of a killed job's rerun state lived only in memory:
- `Engine.load.rerunWait` (`internal/engine/loadrt.go`), which marks a thread whose job Fyr killed so its rerun goes through full admission (never soft/learned bypass, and an undeclared command is matched by its rerunnable entry).
- `learn.Costs.raise` (`internal/learn/costs.go`), which holds a pending ×1.2 peak raise (`RaisePeak`) for a class with no learned peak yet, waiting for the first run that measures a peak.

After a `fyrd` restart, both were wiped (`Engine.UseSlots` also recreated `rerunWait` anew). A killed job's rerun could bypass admission as a soft learned command or lose its undeclared-class match, and a class killed or hitting `memory.high` on its first run lost its ×1.2 peak raise and could rerun straight back into the same memory pressure.

(2) **What is kept, in the store's key-value table, and when it is cleared.**

| Key | Holds | Cleared when |
|---|---|---|
| `engine.rerunWait` | threads whose killed job waits for its rerun (`thread → entry`) | the rerun is admitted at the gate, the owner cancels it (`HeavyCancel`), or the thread settles, archives, or is gone |
| `slot-costs-raise` | pending peak raise factors per class waiting for a first peak (`class → factor`) | the class learns its first non-zero peak (`Costs.Learn`), the class is reset (`Costs.Reset`), or the stored cost table already holds a non-zero peak at load |

When either map becomes empty, its KV key is deleted (`SetKV(key, "")`). `Engine.Load` reads `engine.rerunWait` and prunes missing or asleep threads; `Engine.UseSlots` keeps what `Load` read rather than overwriting it. `Costs.Learn` writes `slot-costs` before updating `slot-costs-raise`, and `Costs.loadLocked` drops any raise for a class that already has a non-zero peak in `slot-costs`, so a crash between the two writes never applies a raise twice.

Tests: `internal/engine/persist_test.go` (`TestRerunWaitSurvivesRestart`), `internal/learn/costs_persist_test.go` (`TestPendingPeakRaiseSurvivesRestart`), `internal/cgroup/persist_test.go` (`TestJobsPendingPeakRaiseSurvivesRestart`).
