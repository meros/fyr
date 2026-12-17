# V0.stopall-drains: StopAll returns once each stopped process's last output has landed

→ SPEC 0.5 V0.33, V0.46; CLAUDE.md (a flaky test is fixed at its root).

**What failed.** `TestQuietHours` (`internal/engine/quiet_test.go`) failed in CI under load: the drain at the window start (Friday 18:00) got two `thread` frames, where it expects one carrying `quietUntil`. The extra frame had no `quietUntil` and the updatedAt of the thread's first run. It was that run's own end.

**Why.** The run's end is applied on the session's reader goroutine (`read` → `observe` → `Engine.Apply`). `Apply` commits under `e.mu`, then checks the thread invariants and only then sends the frame (`publish`). The test's `h.wait` reads the committed state, so it saw Done before the frame went out. `StopAll` → `Stop` waited only for the process (`c.Done()`), not for its reader, which may still be in that apply. Under load the frame was sent after the test had subscribed and drained at noon, so the 18:00 drain counted it.

**Reproduced.** Load alone did not show it on this host: 100 runs beside 16 busy loops, with `-cpu=1`, and under `-race` all passed. A 50 ms delay put between `apply` and `publish` in `Engine.Apply` made it certain: a subscriber that joined after `h.wait` and `StopAll` still got the run's end frame (`running:false`, `summary:"echo: x"`). With this change, the same delay delivers no late frame.

**Change.** `Manager.StopAll` (`internal/agent/agent.go`) now also waits for the reader of each process it ended (`s.gone`), with a 5 s bound, so everything that process said has been applied and sent before it returns. This is right for shutdown too: the store closes after `StopAll`. `Stop` alone is unchanged, because an effect calls it and it must not wait for a reader that may be applying what started that effect. Sessions handed to the runner (V0.90) are detached, not waited for.

Tests: `internal/agent/stopall_drains_test.go` (`TestStopAllWaitsForTheReader`: a host that holds the run's end in `Apply` keeps `StopAll` from returning; fails on main). `TestQuietHours` and `TestQuietLift` keep their exact frame counts.
