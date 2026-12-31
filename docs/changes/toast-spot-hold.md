# V0.toast-spot-hold: the toast-spot layout check holds the Undo toast instead of racing its wall-clock lifetime

→ V0.toast-spot, V0.fix-flakes. No rule change.

The `V0.toast-spot` section of `web/test/layout.e2e.mjs` failed now and then on its phone part in a full `make test` on a loaded host (speed factor 4.3): "the toast went with the screen change" and "the toast does not hang under the thread's header", with `.m-toast` gone (`text: ""`, `top: -188`). It passed alone.

**The cause is in the test.** The section settles a thread, waits for the Undo toast, opens another thread and then measures where the toast stands. The toast lives `PHONE_UNDO_MS` (5 s; the desktop's `UNDO_MS`, 6 s) of wall time from when it appears (`web/src/state/commands.ts`). The test's soft waits stretch with the host's load, so on a busy host the toast was gone before the check. The desktop part had the same race.

**The fix.** The section sets `window.__fyrHoldToast` before it settles. While it is set, the client starts no expiry timer for a toast, so the toast stays until the next one replaces it. The section checks where the toast stands, not how long it lives. Nothing else reads the flag, and a navigation clears it. No other section sets it.

**Numbers.** Without load, Settle to the check takes 0.7 s, and 2.0 s at 10x CPU throttle. With 8 busy loops on 8 cores and 30-40x throttle, it took 3-28 s. Without the hold, 3 of 6 runs failed the phone checks with the gate's data, and 1 more failed the desktop part. With the hold, 6 of 6 passed (5.8-9.2 s).

*Amended by V0.passing-states: every section holds its toasts, and a held toast keeps its Undo.*
