# V0.settle-keeps-wake: a settled thread keeps its wake-up, and comes back when it fires

→ SPEC 7.4, 7.6, V0.wakeups-via-watch, V0.quota-reset-wake, V0.203, V0.settle-request. Closes #1074.

**Why.** A thread whose work was done stayed open in the inbox only because a wake-up hours or days ahead would be lost if it settled: settling suspended every watch of the agent (7.4), so a settled thread's reminder never fired. The owner was asked "done?" on such threads and settled them by hand, and agents worked around it (deleting the reminder and keeping the date elsewhere).

(1) **Which watches survive settle.** A wake-up: a watch of the agent or the owner whose condition is a time (`at`) or a quota reset (`quota`) and whose then is notify. It is no longer suspended by settle; archive still suspends it. Every other watch (a change reaching a phase, a condition, a push, the run's end, idleness, and any `any`/`all`/`not`) still waits while settled, as before: it has no time, so the owner could not see when the thread would return, and a thread that waits on its own change is not done.

(2) **The threshold.** A wake-up 4 hours or more ahead (`SettleWakeAhead`) does not count as work going on for "settle when done" (V0.203 `workDone`), so `settle_request` settles the thread on a project that settles on request, and offers Settle otherwise. A nearer one still counts: the thread stays in Moving with "wakes 14:30" until it fires. The row still shows the far wake-up while the thread is unsettled; the snooze until done still waits for it.

(3) **When it fires.** A wake-up that fires on a settled thread clears the settle (event `thread.woken`), so its notice wakes the agent with the note, as on an unsettled thread. The row moves back from Settled to the inbox by itself, beside what the owner does: nothing takes the focus, opens or reloads (U26). A wake-up the owner settled by hand also survives, whatever its distance.

(4) **Shown, and dropped.** The settled row shows the wake-up chip on both fronts (the shared row of `row-ui.tsx`). There it is the clock and the whole date ("Jan 4 09:00"; the word "wakes" is the clock's, and stays in the tooltip and the label), and the title gives way to it (at most 35 % of the row), where other rows cut the chip to a quarter of the row: on a settled row the date is the news. The thread's details keep the Wakes line with Cancel (`thread.cancelWake`, unchanged), so the owner sees when every settled thread will return and can drop it. An agent cannot arm a watch on a settled thread (unchanged), so it cannot keep one asleep and alive without the owner seeing the date.

(5) **Agents told.** `settle_request`'s and `watch`'s descriptions, and the wake-up prompt line, say that a wake-up 4 h or more ahead does not keep the thread open.

Tests: `TestSettledThreadKeepsItsWake`, `TestArchiveStillSuspendsWake`, `TestFarWakeIsNotWorkGoingOn`. The mock `?mock=rail` gives its first settled thread a wake-up in three days.
