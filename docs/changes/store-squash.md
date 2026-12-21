# V0.store-squash: a store opens from schema 5; older stores and the migrations that brought them there are gone

→ amends V0.versioned-store (migrations 1 to 5 and the refusal of shapes from before V0.100), V0.thread-change-pr-twins, V0.train-home-store and V0.train-late-observed (their migrations), V0.structure-cost (2) (the frozen load passes). A rule change: which stores a build opens changes.

Why: every store a host runs was at schema 5 when this was decided. Migrations 1 to 4 (the load passes of `core.Migrate` and `core.MigrateRecord`, the PR twin fold, the drop of an ended change's train twice) and migration 5 (indexes and fixed-width times, which a new store's schema already has) could no longer run on anything, but each was kept, with its tests, and the frozen load passes guarded by a hash.

(1) **Base version 5.** `store.BaseVersion` is the oldest schema a build opens, and a new store (no version, no records) starts there. Later migrations number from it.

(2) **Older stores are refused, unchanged.** A store below 5, or one with records and no version, fails to open. The error names its version and a release that migrates it to 5. That release is opened on it once, and then this build. Moving `fyr.db` aside also works and starts empty.

(3) **Gone:** migrations 1 to 5, the check for shapes stored before V0.100, `core.Migrate`, `core.MigrateRecord` and their passes. The tests that only tested them go too. `core.FoldSamePR` and `core.DropEndedTrain` stay: the reduce still uses them.

What the owner sees while typing: nothing.
