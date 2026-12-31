# V0.sleep-mark-order: a row no longer waits for the wake after its work was thawed

→ V0.sleep-hold (6). No rule change.

Situation: the owner presses Go on right after the computer woke, or the hold ends by itself, on a loaded host. The thread's row could say "Waits while the computer wakes up" until the next sleep or a restart of fyrd, although its work ran and its agent had been told so. `TestSleepHoldGoOn` met it once in CI: the row was still frozen 2 minutes after Go on.

**Cause.** The freeze before a sleep does not wait for the rows, so it marks them from a goroutine, which can run as late as after the wake. A mark read the hold's phase, let the lock go, and then wrote the row. The tick that thaws the work and clears the row did not take the lock that orders the marks. A Go on between the mark's read and its write cleared the row first and ended the hold; the mark then froze the row again, and an ended hold never looks at a row.

1. The tick takes the marks' lock from reading the hold to its last write, as a mark does. A mark comes wholly before the thaw, which then clears it, or after the end, where it writes nothing.
2. A mark reads which work is held under that lock, not before it, so a late one does not mark a thread whose work was already thawed.
3. Two more of the same kind, found by reading, had worse ends. A tick during the freeze itself could see nothing held yet and end the hold: the work frozen a moment later had nobody to thaw it. The freeze and a tick's thaw now exclude each other. And the wake wrote why new heavy jobs wait after it let the phase go, so a hold that ended in between kept the queue shut; that reason is now written with the phase.

**Tests.** `TestSleepHoldGoOnDuringALateMark` presses Go on between a mark's read and its write, and `TestSleepHoldTickDuringTheFreeze` ticks inside the freeze. Both fail without the locks, the first with the state CI showed. The third order has no test of its own: the reason and the phase are written under one lock.
