# V0.persist-delayed-pushes: delayed done/blocked and quota-reset pushes survive a front restart

→ #538, V0.persist-runtime-state, V0.survive-update, V0.notification-polish, V0.quota-reset-wake.

(1) **The cause.** The front delays `done` and `blocked` attention pushes and `quota` reset pushes by `NotifyDelay` (20 s) so a quick follow-up turn or an active watch suppresses them. Those timers lived only in memory (`noticed` + `time.AfterFunc`). A `fyrd` restart within those 20 s lost them: the host cache came back with the thread already in `done` or `blocked`, so `load` saw no transition to notify, and for a quota reset the host had already recorded the reset in persisted `quotaResetSent` (`V0.persist-runtime-state`), so the loss was final.

(2) **What is kept, in the front's key-value table, with its expiry.** Pending delayed pushes are stored under `front.pendingPushes` (each entry carries its kind, host, thread, expected state or quota window, and due time), with an expiry of 1 h past `Due`. Entries past their expiry are dropped when loaded and when next saved.

(3) **Re-arming, cancellation and no double-push.**
- When a thread's attention changes before the deadline, any pending attention push for it is cancelled and removed from `front.pendingPushes`; moving to `working`, `settled` or `archived` cancels any pending quota-reset push for it too.
- When `Run` stops, active timers stop without deleting their entries from `front.pendingPushes`, so a graceful shutdown neither drops them nor fires after stop.
- On startup, loaded entries wait until their host connects and delivers fresh state (`load`), so a restart never pushes against a stale disk cache. Once synced, an entry whose thread no longer matches (seen, replied/working, settled, archived, or gone) is dropped; a still-valid entry is re-armed for its remaining `NotifyDelay` or dispatched at once if already due.
- Each entry is removed from `front.pendingPushes` when it fires (before delivery), so a restart after delivery never double-pushes.

Tests: `internal/front/notify_persist_test.go`.
