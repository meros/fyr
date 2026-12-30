# V0.timeout-in-exec: a leftover caught in exec is not ended before its command line is read

→ V0.176 (a leftover under `timeout` keeps its timeout; that rule now holds in this case too). No rule change.

**The flake.** `TestV176BLiveThreadKeepsLeftoversUntilIdleLimitUnlessKeptOrTimed` failed once in a full run: the tracker ended `timeout 3h sleep 306`. Its line named the process `timeout`. With the command line known the name is `sleep`, so the tracker had only the word `timeout`, without the duration.

**The cause.** In exec the kernel sets a process's new comm before its new command line. `procfs.Argv` gives the comm in place of an empty command line, so for that moment the process reads as `timeout` with no arguments. The test's helper took this for a finished exec, and the test's clock is its own, so all its ticks fit in that moment on a busy host.

**The product could do the same.** A leftover tree of a thread idle for 30 minutes, in which a `timeout` was in exec at the minute's look, had no end of its own and was ended. A keep by text was missed the same way.

**What changed.**

1. `procfs.ReadArgv` also says whether it read the real command line.
2. For idleness, a leftover with an unreadable command line in its tree waits until it is read, at most the 2 minutes of grace: a process that never has a command line still ends.
3. The test helpers wait for the real command line.

**Also: data races in `internal/cgroup`'s tests under `-race`.** There were two, and the tests that failed with them only ran beside them. The fake host's list of `systemctl` calls was read without its lock while `Tree.reweight` wrote from its goroutine. The load probe's `spin` kept its result in a plain global, which two bursts at once both wrote; it is atomic now. The value was never used, so no measurement was wrong.
