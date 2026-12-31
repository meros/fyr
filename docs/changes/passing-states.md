# V0.passing-states: the layout test no longer waits for a state that only holds for a moment: V0.162 follows its rows by id, and toasts are held in every section

→ V0.bulk-settle-seen-flake, V0.toast-spot-hold, V0.press-under-load. No rule change. Tests only: the app reads one flag that only the layout test sets.

**The flake.** One local gate on a host short of memory failed two checks: `V0.162 desktop: the toast does not name the kept pinned thread ("")` and `⇧E left 1 unpinned seen rows`.

**The cause.** ⇧E settled all five seen rows. The open thread was one of them, so the app opened the next one, an unread thread, and marked it seen `SEEN_DELAY_MS` (1.5 s) later, as it should. The check waited for Finished to hold no seen row, which is true only until then. A test that looked later waited for something that could not come, and while it waited the toast (6 s) went too: one missed moment, both failures. A 1.5 s pause between the key and the first look gives the same two lines every time. V0.press-under-load found the same wait in V0.189.

**How the others were found.** The whole layout test ran on two builds that make the passing states short. With threads marked seen after 30 ms, only V0.162 raced that. With toasts of 300 ms, three sections raced the toast: V0.162, V0.settle-subgroup (its Undo was gone before the press) and V0.hold-and-stopped.

**The fix.** No sleep and no retry.

1. V0.162 desktop notes which rows are seen before ⇧E and waits for those to leave. A failure names the rows.
2. `window.__fyrHoldToast` is set in every page of the layout test, not in V0.toast-spot alone, and while it is set the toast's Undo works as long as the toast stays. No section checks how long a toast lives; the Undo window's limits have unit tests (`web/test/desktop-phone-parity.test.ts`).
3. A page load that times out while the navigate call is still pending fails its section. It ended the whole run before, as an unhandled rejection, when the host stopped the test for more than a minute.
