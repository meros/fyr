# V0.engine-tests-race-free: the engine's tests pass under the race detector

→ V0.fix-flakes, V0.147 (11). Its own change, by the rule on test problems.

`CGO_ENABLED=1 go test -race ./internal/engine/` reported 18 data races and failed about 25 tests on main. The gate does not run `-race`, so none showed. Each race was between a test and an effect the engine runs on its own goroutine (an automatic title, an auto-fallback, a deploy, a runner's reader); none was between two engine code paths.

(1) **The engine's clock is swapped atomically.** `Engine.Now` was a field that tests replaced (`h.e.Now = ...`) while effects read it. It is now a method over an atomic pointer, and `SetNow(f)` replaces it (nil puts the wall clock back). Every `e.Now()` call reads the same; a sim or test sets its clock with `SetNow`.

(2) **A fake clock is moved with `setClock`.** `bare` and the sim give the engine a clock that reads a `time.Time` the test moves. The test wrote it bare (`*now = now.Add(...)`) while an effect read it. `setClock` writes it and `readClock` reads it under one test lock; the test goroutine, the only writer, may still read it bare.

(3) **A log capture is a locked buffer.** Tests captured `log` into a `bytes.Buffer` that an effect's `log.Printf` wrote while the test read it. `logBuf` (`internal/engine/primitives_test.go`) locks each write and read; the invariant tests, the guard tests and the sim's log use it.

(4) **A runner's log ends with its test.** `rnr.Server{Logf: t.Logf}` logged from the runner's reader goroutine after the test had ended, which races with the test's end. `testLogf(t)` drops a line written after the test's cleanup.

(5) **`TestAutoDeployOneAtATime` sets its busy hook before any effect runs.** It wrapped the engine's hooks again (`guardDeps`) halfway through, while a deploy effect read `DeployGate`. The busy hook is now set at the start, not busy, and turned busy under its lock.

**Result:** `go test -race ./internal/engine/` passes: 0 races in three runs (one, then `-count=2`), where main showed 18.

**Gate.** pr.yml does not run it yet: the package takes about 3 minutes and 2 GB under `-race` on the one runner, beside the gate's 8 to 13 minutes. `make test-race` runs it; run it after a change to the engine's goroutines or its test helpers. Adding it to the gate is a separate decision.
