# V0.queue-in-moving: a thread that waits to run is a row in Moving without you, and the owner orders the queue from there

*Amended by V0.workspace-section: a queued thread of a workspace is in its workspace's group; Reorder queue on Moving's header still holds it.*

→ V0.137, V0.163, V0.199, V0.waiting-folds, V0.admission-tidy, V0.grow-waits-moving, V0.stable-groups, SPEC 13.1 (U1). *Replaces V0.137's section "Waiting to run" (and V0.waiting-folds, which folded it); V0.137's numbering, priority waits, one part per host and `host.slotOrder` stand.*

A thread that waits for a heavy job moves without the owner as much as one that runs: nothing is asked of them. Its own section made it jump out of Moving when its job queued and back when the job started, so a row moved under the owner for a reason that is not news, and the list had a seventh section that came and went.

(1) **No queue section.** `SECTIONS` is Your move, Finished unread, Finished seen, Moving without you, Snoozed, Settled, on the rail, the phone's strip and in j/k. A thread the queue holds is in Moving without you wherever its attention would put it (a turn that ended on the wait is not finished), except in Your move, where the owner acts on it first. A pinned queued thread is in the pinned block like any pinned thread.

(2) **Its place is stable.** It is ordered by arrival like every Moving row (V0.stable-groups): the time it came into Moving is kept while it runs, waits for a slot and runs again, also when its turn ended on the wait. A new queue order moves no row.

(3) **Its row says it waits.** Its state icon is the waiting one, also when its turn ended on the wait. Its line ends with the queue's words as before: the head "waiting: needs ≈ 30 % CPU, 5 % free", the others "waiting (1 ahead) · needs ≈ 20 %", cut at the line's end like the rest of the line (the tooltip and the reorder view hold the whole reason).

(4) **The owner still orders it.** While a host's queue holds two threads the list shows, Moving's header has **Reorder queue** (desktop and phone). The owner's press draws the queue in its order above Moving's other rows, as V0.137 drew it: one part per host, under its name when more than one has a queue, Fyr's own tests first and not movable, the place of each ("#2") and "The next waits: …". The desktop's place is the grip (drag, Alt+↑/↓); the phone has ↑, ↓ and the handle of 44 px beside each row (a row there swipes, so a drag on it would fight the swipe). **Done** puts the rows back in their places. A row that leaves the queue leaves the block; the mode ends when no queued thread is left to draw.

(5) **No interruption.** Nothing opens by itself: only the owner's press shows the order, and a poll changes the numbers in place, never the focus.
