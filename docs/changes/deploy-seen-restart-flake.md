# V0.deploy-seen-restart-flake: a closed engine runs no deploy pass

→ SPEC 0.5 V0.111, V0.deploy-seen-persist.

`TestDeploySeenSurvivesRestart` failed once on a busy host during a full `make test`: "closed asks not pruned from kv on restart: raw={"t_…/d_…":"held"}". It passed 100 of 100 runs alone and beside 12 busy loops under `-race`.

The cause was a race between engines. The test "restarts" by starting a new engine on the same store, but it never stopped the old one. The second engine (h2) shared the test's `DeployBusy` func, and every Apply on thread b, its own wait line included, started another auto-deploy pass with a bare `go`. When such a pass ran late, it saw busy turned off, approved b's deploy inside h2, and wrote h2's stale `deploySeen` (`{a/d1: held}`) to the shared kv after the last restart had pruned it. A 400 ms delay in h2's second `DeployBusy` call reproduces this every time on main: h2 runs one deploy and its stale entry lands after the check.

The fix:
- The auto-deploy pass (`autoDeploy`) and the sweep after a deploy ends now run through `goBG`. `Close` waits for a pass in flight and starts no new one. The gate's context comes from the engine, so `Close` also cancels a gate still reading git. In fyrd, a restart already ended the process; now `Close` means the same for this goroutine.
- The test closes each engine before it starts the next, as a real restart does. It also asserts that a sweep on the closed h2 runs no deploy.

With the fix, the same delay passes: h2's late pass still runs, but before `Close` returns. It sees busy and does nothing.
