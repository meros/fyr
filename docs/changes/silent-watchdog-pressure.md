# V0.silent-watchdog-pressure: the silence watchdog marks a silent turn before the 15-min invariant, also while the host thrashes

→ SPEC sections 3, 5, 6 and 7; fixes V0.silent-turn-watchdog under V0.153 and the `thread-run-silent-stuck` invariant (V0.thread-invariants-recent-bugs).

The incident: after a host restart Fyr adopted a running agent whose turn then said nothing. The host was under memory pressure for that whole quarter hour (the job slowdown stayed between 5× and 24×, the agents' memory stall went critical again and again). The watchdog checked at 10 min, saw the pressure and skipped its mark, then armed its next check a whole `SilentAfter` (10 min) later. So `thread-run-silent-stuck` fired at 15 min and the thread showed no "not responding" row.

Now, while the host is pressured, `watchSilence` checks again often (every tenth of `SilentAfter`) and waits at most `Config.SilentPressureWait` (default 4 min) past `SilentAfter`. After that it marks the turn unresponsive anyway, at 14 min, so before the invariant fires. The reason names the pressure ("it said nothing for 14 min in a running turn, under memory pressure"). Marking a turn unresponsive kills nothing. The automatic restart that the mark arms is still held while the host thrashes (V0.153, `TestNoAutoRestartUnderPressure`).

Test: `TestSilentTurnIsMarkedUnderPressureBeforeTheInvariant`. The pressure stays on for the whole test. Before the fix the mark never came; now it comes only after the pressure wait.
