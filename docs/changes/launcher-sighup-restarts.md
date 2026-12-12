# V0.launcher-sighup-restarts: the SIGHUP test no longer caps the launcher's starts, so a restart that dies before its line does not end Run

→ tests only; amends no rule. Follows V0.launcher-sighup-flake.

**The flake.** After V0.launcher-sighup-flake, `TestLauncherReloadsOnSIGHUP` failed again in a PR's CI (`nix build`, on a host short on memory) with `Run returned after 1 starts, want 2: <nil>`. Run had not stopped on exit 75. The test set `maxStarts = 3`, and Run returns nil once it has made that many starts. The test counts the lines its fake fyrd writes, not the launcher's starts. So when two restarts after the SIGHUP died before writing their line, Run made start 2 (dies, crash path, 1 s backoff), then start 3 (dies), hit the cap and returned nil with one line written. On a host short on memory, the kernel can kill a fresh test binary (each fake is one) before it reaches its first write, so the case is real there. A cap that ends Run quietly made that look like a launcher that stopped on a reload.

**Reproduced.** Plain load does not trigger it: the launcher tests, `-count=100 -parallel=32` beside six busy loops, pass on main. A fault injected into the `hup` fake (SIGKILL itself before its line on its 2nd and 3rd start, as an OOM kill does) makes the test on main fail at once with the same message as CI. With this change the same injection passes, because the launcher's 4th start writes the line.

1. `TestLauncherReloadsOnSIGHUP` sets no `maxStarts`. The launcher starts the build again after a death, as it does in production. Only the stop file ends Run, or the launcher's own crash-loop bound (6 crashes in a minute), which returns an error the test reports.
2. A cleanup signals the launcher to stop, so a failed test does not leave Run restarting fakes.
3. When Run returns too early, the failure prints the fake's `daemon.log`, so the next flake shows how its fakes ended.
4. The launcher is unchanged: `maxStarts` is a test-only knob, and production restarts after any exit 75 or crash.
