# V0.deploy-drain-test-race: deploy drain tests advance on polls instead of racing sleeps

→ V0.13, V0.24, V0.39, V0.83, V0.fix-flakes. Its own change, by the rule on flaky tests.

`TestDeploySwitches` and `TestDeployReportsProgress` in `internal/deploy/deploy_test.go` each spawned two separate goroutines: one slept 60 ms and set `h.running` to `["t1"]`, and another slept 120 ms and set `h.running` to `nil`. Under scheduler load, the 60 ms goroutine can run after the 120 ms goroutine and overwrite `h.running` back to `["t1"]`, leaving `Deployer.switchTo` blocked in its drain loop until the test timeout. `TestDeploySwitches` also checked drain behaviour with a `time.Since(start) < 110*time.Millisecond` wall-clock assertion, and `TestDeployReportsProgress` could miss `"t1,other"` if build/test/snapshot took longer than 60 ms. Two neighbouring tests in the same package had smaller sleep-for-wait patterns: `TestNewerDeployCancelsPending` slept 50 ms waiting for the first deploy to reach drain, and `TestDrainedDeployCutsNothing` slept 40 ms before clearing `h.running`.

Reproducing before the fix: `go test -count=50 -timeout=60s -run '^(TestDeploySwitches|TestDeployReportsProgress)$' ./internal/deploy` hung `TestDeployReportsProgress` inside `switchTo` (`deploy.go:508`) until the 60 s timeout, and running `TestDeploySwitches` with `-count=50 -timeout=15s` beside `2 * nproc` CPU busy loops hit the same hang in `switchTo`.

(1) **Deterministic poll steps on the test `host`.** The fake `host` in `internal/deploy/deploy_test.go` now holds `runningSteps [][]string` and counts `runningCalls`. When `runningSteps` is non-empty, each `Running()` call pops and returns the next snapshot in order under `h.mu`.

(2) **No sleeping goroutines or wall-clock checks in drain tests.** `TestDeploySwitches`, `TestDeployReportsProgress` and `TestDrainedDeployCutsNothing` declare their exact `runningSteps` sequence (`{"t1", "other"}`, `{"t1"}`, `nil`; or `{"busy"}`, `nil`). `TestDeploySwitches` asserts that all three polls occurred (proving the requester's own turn had to finish before the switch), and `TestDeployReportsProgress` asserts the exact drain sequence `"t1,other | t1"`.

(3) **Channel synchronization in `TestNewerDeployCancelsPending`.** Instead of sleeping 50 ms, `TestNewerDeployCancelsPending` waits on `d.OnProgress` for `Phase == "drain"` before launching the second deploy, matching `TestDeployNowStopsTheDrain`.
