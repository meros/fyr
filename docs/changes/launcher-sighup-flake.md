# V0.launcher-sighup-flake: the launcher's tests write their fake fyrd without the "text file busy" race, and the SIGHUP test waits on real signals

→ tests only; amends no rule.

**The flake.** `TestLauncherReloadsOnSIGHUP` failed in a PR's CI (`nix build`, all packages in parallel on a busy runner) after 10.45 s with `0 starts, want 1`. The launcher had not been slow to start the fake fyrd: it never started it. `build()` wrote each fake `fyrd` script with `os.WriteFile`, and the launcher tests run in parallel. While that write fd is open, another test can fork; the child inherits the fd until it execs, and Linux refuses to exec a file that some process has open for writing (ETXTBSY, golang/go#22315; the same race as V0.agent-test-etxtbsy and V0.train-script-etxtbsy). The launcher's `cmd.Start` then failed, `Run` returned that error at once, and the test did not look at it: it polled the starts file for its whole 10 s budget and reported 0 starts.

**Reproduced.** The launcher tests, `-count=30 -parallel=32`, with four busy loops beside them: three failures with `fork/exec …/fyrd: text file busy` (`TestLauncherPinForcesSeed` twice, `TestLauncherWritesProbationOK`), which return Run's error and so show the cause the SIGHUP test hid. The SIGHUP test alone, `-count=50` under the same load, passes: it needs a parallel test that forks.

1. `build()` writes the script through `writeExec` (`internal/deploy/launcher_test.go`): a short-lived `/bin/sh` writes it and makes it executable, so the test process never opens it for writing. After the change: the launcher tests `-count=100 -parallel=32` and the whole package `-count=3`, under four busy loops, pass.
2. In `TestLauncherReloadsOnSIGHUP`, waiting for a start fails at once with Run's error when Run returned, instead of 10 s later with a count. The 10 s bound now only stops a hang.
3. The `hup` fake writes its start line after `signal.Notify`, so a test that saw the line may send SIGHUP. The 100 ms sleep that stood in for that is gone.
4. The launcher itself execs a build that a deploy wrote in another process, which has closed it long before the switch, so production has no such race.

*Amended by V0.fakebin: the helper is now `fakebin.Write` in `internal/testkit/fakebin`, shared by all packages.*
