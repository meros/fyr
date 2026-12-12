# V0.script-limit-child-flake: the script limit test starts its limit once the script has recorded its child

→ a test only; amends no rule.

**The flake.** During a full `go test ./...` on a host short of memory with several heavy jobs running, `TestScriptActionLimitKillsBackgroundChild` in `internal/engine` failed with `bad child pid ""`. The test gave `runScriptLive` a 300 ms context and the script `sleep 600 & echo $! > child.pid; wait`. The shell opens `child.pid` (the redirect) before `echo` writes to it. When the 300 ms ran out between those two steps, the limit killed the shell and left an empty file. When it ran out before the redirect, the test failed with "did not record its child" instead. Run alone the test passed 10 of 10, and 100 of 100 beside one busy loop per CPU: the shell needs far less than 300 ms unless the host is starved.

**How it was confirmed.** With the limit cut to 3 ms, the old test failed 193 of 200 runs at the same step (no pid file yet): the time limit is a race with the script recording its child. `runScriptLive` and `proc.Command` are right: the test read the pid before the script had written it.

1. The test's limit is a context it sets off itself once `child.pid` holds the pid, not a wall-time timer. That context's `Err` reports `DeadlineExceeded`, as a time limit's context does, so `runScriptLive` still says "stopped after the time limit".
2. The script writes the pid to `child.pid.tmp` and renames it to `child.pid`, so the test never reads a half-written file.
3. "Returned at once" is measured from the moment the limit fires, not from the start. With these changes the test passed 200 of 200 beside two busy loops per CPU, and 3 of 3 under `-race`.
