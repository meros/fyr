# V0.engine-fewer-copies: the engine keeps one copy of each thread, not three

→ V0.structure-cost (4) (the stored bytes, the tick's copies), V0.settled-lock-cost (a record is never changed in place), V0.fyrd-pprof (the profile that found them). *Amends what the engine keeps beside each thread record.*

(1) **Why.** A heap profile of a live host with 1,631 threads (V0.fyrd-pprof) showed two extra copies of every thread, settled ones included:
- `tickCopies` (27.6 MB): the invariants' tick kept a deep clone (`core.CloneThread`) of every thread, so it could check them without `e.mu`.
- `storedOf` (19.5 MB): the engine kept each thread's and view's marshalled JSON, so `stage` could tell whether a reduce changed anything.

(2) **The tick reads the records.** A record is never changed in place (`e.threads`, V0.settled-lock-cost): a reduce works on a clone, and commit puts the new record in its place. The tick checks only read. So `tickRecords` hands them the records themselves, and the clone and its cache (`invState.tickCopies`) are gone. Views keep their shallow copy (`cloneViewCopy`).

(3) **Sums, not bytes.** `storedJSON` keeps the SHA-256 of the thread's, the view's and the feedless thread's JSON instead of the bytes. `stage` compares the sum of a reduce's result with them, as it compared the bytes. The staged apply carries its new bytes (`threadJSON`, `viewJSON`) to `persist`, which writes them as before. Each apply still marshals the thread once (twice when it moves `UpdatedAt`).

(4) **Not changed.** The engine still loads every thread (`Engine.Load`, 43 MB on that host). Keeping settled threads smaller is a separate decision.

Tests: the engine's suite; `apply_bench_test.go` checks the kept sum against the stored thread. Under `-race` several engine tests report races, all in tests' shared log buffers and none in the tick or a record; the three checked on `main` (`TestThreadInvariantSelfWakeChurn`, `TestThreadInvariantFailureChurn`, `TestQuotaFirstLimitArmsWaitAndContinues`) fail the same way there.
