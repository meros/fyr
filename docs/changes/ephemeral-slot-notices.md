# V0.ephemeral-slot-notices: drop stale thaw and memory notices when the job or turn ends, and ignore sub-100 MB growth

→ V0.guard-wake (5), V0.guard-tidy (9), decision 0029 S2.

(1) **Ephemeral slot notices.** `slot.memory` ("Memory is short on this host … If you can, finish or shrink the job.") and thawed `slot.pause` (`resumed`, "Your heavy work/job runs again: Fyr thawed it.") are `Next` notices about a live job (`Notice.Ephemeral = true`). On CLIs without mid-turn hook draining (such as ACP), or when queued near the end of a turn, they stayed in `Thread.Feed.Queue` and leaked into later unrelated turns. They are now dropped from `Thread.Feed.Queue`:
- when a run ends (`RunEnded` / `KindRunEnded`, `ProcessLost`) with no running background tasks (`RunningTasks() == 0`);
- when a new job is admitted (`KindSlotGranted`), before queueing the new admission notice;
- when a thread's slot is released (`KindSlotReleased` from `dropSlot`, and `slot.memory` alone from `HeavyDone` so a mid-turn post-tool hook can still read a thaw notice that explains a timeout).

Kill, OOM, retry, wake, and admission notices (`killed`, `ended`, `oom`, `retry`, `restarted`, `granted`, `cancelled`) are not ephemeral and stay intact; coalescing a newer notice onto `slot.pause` updates `Ephemeral` so a kill or retry clears it and a thaw after a pause sets it.

(2) **Meaningful growth for `memoryGuard`.** `guard.memoryGuard` requires a non-priority holder's growth to be at least `MemoryNoticeMinGrowth` (`100_000_000` bytes, 0.1 GB, matching `%.1f GB` in `notices.go`) before emitting `NotifyMemory`, so Fyr never blames a job that grew `0.0 GB`. When no holder meets the threshold, `MemTold` stays false so a job that grows meaningfully later in the same episode is still told once.

(3) **Tests.** `internal/core/ephemeral_slot_notices_test.go` (run end with/without background tasks, slot grant, slot release, preservation of kill/OOM/retry/wake notices), `internal/engine/ephemeral_slot_notices_test.go` (slot release via `dropSlot` and `HeavyDone`, new job admission), `internal/guard/tick_test.go` (`TestTickMemoryNoticeIgnoresTinyGrowth`).
