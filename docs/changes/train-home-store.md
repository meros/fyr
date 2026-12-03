# V0.train-home-store: a landed change's train condition goes on every store, and the load passes are frozen

→ amends V0.train-home (4) and V0.versioned-store.

Why: V0.train-home put "a change that landed or ended keeps no train condition" in `core.Migrate`. Since V0.versioned-store that function runs only as store migration 1, once per store, so on every store that already existed the pass never ran: merged and live changes kept "train failed", and change_list listed them as open (a landed or live change with a failed condition is open by V0.96 (1), which is right; the condition was wrong).

(1) **Migration 3.** A new store migration runs `core.DropEndedTrain` on every change of every thread and on every host record: a change that is not in flight (not working or review) loses the `train` condition Fyr read. A train condition the owner or an agent set stays, an in-flight change keeps its own, and no other condition is touched. The drop leaves `core.Migrate`, which is back to what migration 1 ran.

(2) **Frozen load passes.** `core/migrate.go` says that `Migrate` and `MigrateRecord` are migration 1 and that a new repair is its own pass run by a new numbered migration. `TestLoadPassesFrozen` pins the code of that file (comments left out) and fails with that rule when it changes.

Tests: `TestOpenDropsEndedTrainAtVersionTwo` (a store at version 2: the live, abandoned and landed changes and records lose the observed train condition, the in-flight ones and an agent's keep it, `deploy:prod` stays, a second Open changes nothing); `TestLoadPassesFrozen`.
