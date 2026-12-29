# V0.fakebin: every test that runs an executable it wrote writes it without the "text file busy" race

→ tests only. No rule change. Extends V0.agent-test-etxtbsy and V0.launcher-sighup-flake.

**The flake.** `TestReadUsageTimeoutEndsWhatAgyStarted` (`internal/cli/agycli`) failed once in a full test run on a busy machine: `fork/exec …/agy: text file busy, want the deadline`. The test wrote its fake `agy` with `os.WriteFile` while a parallel test forked; the child held the inherited write fd until it execed, and Linux refuses to exec a file that is open for writing (ETXTBSY, golang/go#22315). It is the race the two earlier entries fixed in their own packages.

**Reproduced.** The package's two parallel tests, `-count=300 -parallel=32`, with four busy loops beside them: 3 `text file busy` failures. After the change, `-count=1000` under the same load: none.

1. The helper that lets a short-lived `/bin/sh` write the file, so the test process never opens it for writing, was copied in `internal/agent` and `internal/deploy`. It is now one function, `fakebin.Write` (`internal/testkit/fakebin`), and both copies are gone.
2. Every test that writes a file and then runs it, or has git or a script run it, uses it: `cmd/fyr`, `internal/cli/agycli`, `internal/cli/claudecli`, `internal/engine`, `internal/engine/rootrun`, `internal/ghclient`, `internal/gitwt`, `internal/provider`, `internal/runner`, `internal/setup`, `internal/testkit/authtest` and `scripts`. Only some of these run beside a parallel test today; the others would get the race with the first `t.Parallel()`.
3. Tests that write an executable nobody runs (release assets, files that are only found, read or committed) keep `os.WriteFile`.

*Amended by V0.exec-write-guard: a test now finds an executable written with `os.WriteFile`; the ones nobody runs are marked `// never run`.*
