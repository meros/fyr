# V0.undeclared-idle-persist: each thread's undeclared-work idle baseline outlives a fyrd restart

→ #540, V0.persist-runtime-state, V0.survive-update, V0.164 (1).

(1) **The cause.** `learn.Detector` kept each thread's idle level (`CPU`, `Mem`) in memory only. After a `fyrd` restart the first reading of every thread seeded its idle level, so undeclared memory-heavy work already running across the restart became the baseline and was never flagged until it ended. An admitted job running across a restart could likewise overwrite the thread's baseline on its first reading.

(2) **What is kept, in the store's key-value table.** Key `undeclared-idle`: a map of thread ID to `{cpu, mem, at}` (`savedIdle`), wired to the store in `cmd/fyrd/wire_heavy.go`.
- **Restore.** On the first `Observe` after start, entries within `idleTTL` (24 h) load into a pending map. When a thread first appears in readings, its saved level restores `idle` and `seeded` directly instead of seeding from that first reading; the first reading still enters the window history so sustained heavy memory flags after `After` (and `FlagNow` can act immediately under critical stall). A tick without a CPU reading (`r.CPU == nil`, the first reading after a restart) does not enter the quiet median, so CPU-heavy work at restart does not nudge the restored baseline.
- **Save and throttle.** Seeding a new thread, removing an ended thread, or pruning stale entries writes immediately (outside the detector's lock, serialized by `saveMu`). Quiet-reading drift writes at most once a minute (`idleSaveEvery`); long-lived threads refresh their timestamp hourly (`idleRefreshEvery`) so they stay within `idleTTL`.
- **Pruning and bound.** A thread that leaves the readings (its CLI ended) is deleted from `threads` and removed from KV immediately, so a later fresh CLI starts from its own reading. Saved entries that never reappear after a restart are pruned once `idleSpan` (10 min) has passed since load; entries older than `idleTTL` (24 h) are dropped on load and save. The persisted map is capped at `idleMaxEntries` (200 newest entries) so KV cannot grow without bound.

(3) **Unchanged.** A thread with no saved baseline (a new thread, a thread after its previous CLI ended, or a detector without `KV`) still seeds from its first reading (V0.164 D15). Normal idle threads, including flat baselines of servers and gradually growing CLIs, keep their idle level across restarts and are not falsely flagged.

Tests: `internal/learn/persist_test.go`.
