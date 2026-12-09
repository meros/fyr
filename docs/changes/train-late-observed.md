# V0.train-late-observed: late train observations ignore merged or closed changes, and leaving in-flight drops observed train

→ amends V0.merge-train, V0.train-home (4), V0.train-home-store and SPEC 8.4.

Why: a merge train that finishes or bisects after one of its PRs has already merged still emits `train.observed` for that PR's head. `reduceTrainObserved` checked only `c.Phase.Ended()` (`abandoned` or `reverted`), not `!c.Phase.InFlight()` or `!c.PR.Open()`, so a late `train: fail` attached to a `landed` or `live` change after its landing time and kept it on the open change list (`live · train failed`). In addition, `ChangePRObserved` dropped observed `CondTrain` only on `pr.observed`, not on other transitions out of `InFlight`. Because stores already at schema version 3 never re-run migration 3, existing affected records stayed polluted.

(1) **Late observations ignored.** `reduceTrainObserved` ignores `train.observed` for any change with `!c.Phase.InFlight()` or `!c.PR.Open()` (in addition to a nil change or head mismatch): no `train` condition is written, `TrainFresh` is not set, `UpdatedAt` does not move, and no notice is queued.

(2) **Leaving in-flight drops observed `train`.** Every transition out of `InFlight` (`setPhase` to `landed`, `live`, `abandoned`, or `reverted`; `ChangePRObserved` on any non-open PR; folding changes in `foldChange`) drops the observed `train` condition (`Source == ByObserved`). Conditions set by the owner or an agent and non-train conditions (such as `deploy` or `deploy:prod`) stay untouched.

(3) **Migration 4.** A new numbered store migration in `internal/store/migrate.go` runs `core.DropEndedTrain` on every change of every thread and on every host change record, clearing affected records on stores already at version 3. Frozen `internal/core/migrate.go` is untouched.

Tests: `TestTrainObservedIgnoresNotInFlightOrClosedPR`, `TestLeavingInFlightDropsObservedTrain` (`internal/core/train_test.go`); `TestOpenDropsEndedTrainAtVersionThree` (`internal/store/migrate_test.go`).
