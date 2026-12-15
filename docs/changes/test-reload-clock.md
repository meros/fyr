# V0.test-reload-clock: a test that restarts the engine keeps the test's clock

→ V0.engine-tests-race-free (the fake clocks), V0.restart-ends-work.

From 2026-12-15, `TestObservedBranchIsOneHostRecord` failed on every run, in CI and locally. It was a time bomb, not a flake. `bare` sets the engine's clock to 2026-11-15 10:00 UTC. The test then restarted the engine on the same store with `New(st)` and `Load()`, and that new engine ran on the wall clock. `loadRecords` drops a landed or abandoned record once it is older than `endedKeep` (30 days) by `Now()`. So once the real date passed the fixed one by 30 days, the reload dropped every record and the thread showed no changes.

The test helper `reload(t, st, old)` restarts the engine: a new engine on the same store and on the old engine's clock, set before `Load`. `TestObservedBranchIsOneHostRecord` and `TestInvariantCardsAreKept` (the two reloads after `bare`) use it. `bare` now also sets its clock before its own `Load`. The other reloads in the engine tests were already safe: either both engines run on the wall clock, or the test sets the reloaded engine's clock itself.

How it was checked: with `bare`'s date moved to 2024-01-15, which makes the gap to the wall clock much larger, `go test ./internal/engine` fails only in `TestQuotaFirstLimitArmsWaitAndContinues`. That test's expected reset times are written for the 2026-11-15 date, so it compares against the fixed date and never against the wall clock. Nothing else in the package mixes the fixed clock with the wall clock. Both fixed tests passed 200 times out of 200.
