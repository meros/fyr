# V0.agent-test-etxtbsy: the agent package's tests write their fake executables without the "text file busy" race

→ tests only; amends no rule.

**The flake.** `TestLoginPathSkipsProfileOutput` failed in CI with `fork/exec …/sh: text file busy`. The test writes a fake login shell with `os.WriteFile` and then runs it, and the package's tests run in parallel. While the write fd is open, another test can fork; the child inherits that fd until it execs, and Linux refuses to exec a file that some process has open for writing (ETXTBSY, golang/go#22315). `fakeClaude` (`TestSystemJobUsageReachesTheLedger`) and `TestCalibrate` write and run their scripts the same way.

**Reproduced.** The three tests, `-count=1000 -parallel=32`, with four busy loops beside them: 22 `text file busy` failures (12 in another run). Without the busy loops, `-count=100` still failed 3 times. `TestLoginPathFails` could hit it too, but an exec error looks like the failure it expects there, so it never showed.

1. The tests write each executable through `writeExec` (`internal/agent/fakebin_test.go`): a short-lived `/bin/sh` writes the file and makes it executable. The test process never opens the file for writing, so none of its forks can carry such an fd. The same stress run after the change: 1000 rounds, no failure; the whole package `-count=20` under load passes. The package's test time does not change noticeably (0.88 s to 0.93 s).
2. The agent package's own code writes no file that it then runs, so it has no such race.

*Amended by V0.fakebin: the helper is now `fakebin.Write` in `internal/testkit/fakebin`, shared by all packages.*
