# V0.silent-turn-watchdog: a live turn that goes silent after the CLI took its message is marked unresponsive and restarted

→ SPEC sections 3, 5, 6 and 7; extends V0.143 (the watchdog) and fixes the `thread-run-silent-stuck` invariant (V0.thread-invariants-recent-bugs).

The V0.143 watchdog only caught a CLI that never acknowledged a message. A CLI that acknowledged it and then said nothing for good (no output, no open tool, task, ask or approval judge) left the thread `Running` with activity "Starting" for hours; the invariant fired after 8 h 19 min.

`agent.Manager.watchSilence` now checks each session: a live turn with `openTools == 0`, no judge, no ask, no background task, and no output for `Config.SilentAfter` (default 10 min, below the invariant's 15 min) is marked unresponsive ("it said nothing for N in a running turn"). The existing V0.143 path then shows the Needs-you row and restarts the process after `RestartAfter`. A thrashing host (V0.153) defers it.

Test: `TestSilentTurnIsMarkedUnresponsive` (fake CLI word `silent`).
