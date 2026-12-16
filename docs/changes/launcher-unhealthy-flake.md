# V0.launcher-unhealthy-flake: the launcher's unhealthy-deploy test stops on the first 503 instead of racing a 300 ms wall-time budget

→ V0.fast-test-build; tests only, amends no production behaviour.

**The flake.** `TestLauncherRollsBackUnhealthy` failed during a parallel `make test` run (all Go packages alongside Chrome layout tests) after 2.08 s with `was not healthy: /healthz: Get "http://127.0.0.1:…/healthz": context deadline exceeded`, failing the check that the rollback report names the 503 cause (`database`).

**Root cause.** `V0.fast-test-build` added `Launcher.HealthTimeout` and set it to 300 ms in `TestLauncherRollsBackUnhealthy` so the test would no longer spend 8 s retrying 503 responses until `ReadyTimeout` ran out. Because that 300 ms context deadline started before the first `/healthz` request finished, heavy CPU contention could delay scheduling the freshly started fake daemon's `http.Serve` goroutine and completing the first loopback round-trip past 300 ms. `probeHealth` then timed out before ever receiving a 503, leaving `context deadline exceeded` as the rollback reason.

**Reproduced.** Alone (`go test -count=50 -run '^TestLauncherRollsBackUnhealthy$' ./internal/deploy`) and beside 12 or 24 busy loops the test passed (29.1 s alone, 49.2 s under 12 loops). Running 6 parallel test binaries (`-test.count=20` each) beside 32 busy loops reproduced the exact failure: `was not healthy: /healthz: Get "http://127.0.0.1:…/healthz": context deadline exceeded`.

1. `probeHealthN(ctx, addr, maxAnswers)` (`internal/deploy/health.go`) is `probeHealth` capped at `maxAnswers` non-200 HTTP responses when `maxAnswers > 0` (`probeHealth` passes `0`, so production is unchanged). Transport errors before any HTTP response do not increment `answers`, so the probe still retries within `ctx` until the daemon answers.
2. `Launcher` replaces the exported `HealthTimeout` knob (unused outside this test) with an unexported `maxHealthAnswers` field (`internal/deploy/launcher.go`), keeping the production `ReadyTimeout - time.Since(started)` (min 2 s) deadline for `/healthz`.
3. `TestLauncherRollsBackUnhealthy` (`internal/deploy/launcher_test.go`) uses `launcher()`'s 10 s `ReadyTimeout` with `l.maxHealthAnswers = 1`, so it rolls back as soon as `/healthz` answers 503 once instead of waiting out a wall-time budget. `TestProbeHealthStopsAfterMaxAnswers` (`internal/deploy/health_test.go`) verifies that a dropped connection before the 503 does not count against `maxAnswers` and that `probeHealthN` returns without waiting for `ctx`.
4. After the change: 50 solo runs drop from 29.1 s to 6.9 s (~0.13 s each), and 6 parallel binaries × 30 runs (180 total) beside 32 busy loops pass with zero failures.
