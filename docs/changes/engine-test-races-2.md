# V0.engine-test-races-2: two engine tests that came back to the race detector

→ V0.engine-tests-race-free, V0.fix-flakes. No rule change.

`CGO_ENABLED=1 go test -race ./internal/engine/` failed again on main: two tests wrote or read engine state bare while a goroutine of the engine used it. Each race report failed every test that ran in parallel at that moment, so `TestThreadNewPickProviderBalancing`, `TestMergeOnPRRunsAfterEffectResultLands`, `TestMergeConcurrentPollBeforeEffectResultDoesNotWake`, `TestGoalRuleRestartsAfterAHostRestart` and `TestPRWatchAndThreadsOn` failed with them, with no race of their own. The gate does not run `-race`, so neither showed there.

(1) **`TestRerunWaitSurvivesRestart` moves its clock with `setClock`.** Its fake clock was a plain `now` that the test moved (`now = now.Add(...)`) between two `Tick` calls, while the goal-git pass that `Tick` starts on its own goroutine (`sweepGoalGit`) read it through `e.Now()`. The clock now reads with `readClock` and moves with `setClock`, as (2) of V0.engine-tests-race-free says.

(2) **`TestHomeFolderThreadHasNoProject` reads the thread through `e.Thread`.** It read `e.threads[id]` without the engine's lock while the agent's first effect committed that thread (`putThread`). It now reads through `e.Thread`, and a failure prints the project through `projectOf`, which also takes the lock.

**Numbers.** Before, on main: `-race -count=6` of the first group failed 5 tests on 1 race report; `-race -count=30` of the second pair showed 2 race reports. After: both at `-count=50` under `-race` pass with no report.
