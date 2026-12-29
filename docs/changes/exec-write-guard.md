# V0.exec-write-guard: a test that writes an executable with os.WriteFile and does not say that nothing runs it fails the gate

→ tests only. No rule change. Extends V0.fakebin.

**The flake.** `TestFolderEnvDaemonIsNotInFyrdsCgroup` (`internal/engine`) failed once in a full test run: `fork/exec …/direnv: text file busy`. Its helper `daemonDirenv` wrote the fake `direnv` with `os.WriteFile`, and a parallel test's fork held the write fd when it ran: the race of V0.fakebin (golang/go#22315). The helper came after V0.fakebin, and nothing told its author about `fakebin.Write`.

**Reproduced.** `daemonDirenv` written and run 3200 times by 32 parallel subtests, with four busy loops beside them: 26 `text file busy` failures. After the change, the same run: none.

1. `daemonDirenv` and the two tests that write a `post-checkout` hook for git to run (`internal/engine`, `internal/sweep`) use `fakebin.Write`.
2. A test in `internal/testkit/fakebin` reads every `_test.go` under `cmd`, `internal` and `scripts` and fails on an `os.WriteFile` with an exec bit in its literal mode. A line that writes an executable nothing runs (a release asset, a script that is only read or committed) ends with `// never run`. It does not see a mode in a variable, or an `os.Chmod` after the write.
