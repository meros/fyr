# V0.scratch-host-no-agent: a scratch host in a test starts no agent of its own and runs no real CLI, and the engine tests wait for the state, not for 8 seconds

→ V0.fix-flakes, V0.208. No rule change.

Two tests failed once each in one full `make go-test` at a load of about ten per core. Both passed alone.

**`TestAReadOnlyPhoneWritesNothingOnAnyHost`** (`internal/testkit/authtest`): "b's records changed". The record that was new was the thread of the host's own setup run (V0.208), which `fyrd` starts one minute after it starts. Alone the test ends well before that. That run took 146 s, so the thread came between the test's two reads. Every scratch host had this timer, and the thread ran the agent CLI installed on the machine.

1. `setupRuns: "off"` in fyrd's config: the host starts no setup run by itself (its mark, a new project, the projects from before). Absent, nothing changes. The harness sets it for every scratch host.
2. The harness puts a stand-in for each agent CLI (`claude`, `agy`, `pi`) first on a scratch host's agent `PATH`. It says that a test runs no real CLI and exits 1. Two other tests make threads on purpose, and those started the installed CLI too.

**`TestChangeRequestThenReadsThePlaybook`** (`internal/engine`): "timeout waiting for done". The result was right and late: the failed thread's own record says its run ended 10.5 s after it was created, and `wait`, which most of the package's tests share, allowed 8 s.

3. The engine tests' waits for a state end after `hangAfter` (2 minutes), one constant. It is not a budget: a wait returns as soon as the state is there, so a passing test takes as long as before. It only makes a test that hangs fail with its state before `go test`'s own limit does. The package's other waits of 5, 8 and 10 s had the same fault and use it too, except those in `closedinput_test.go` and `unresponsive_test.go`, which another change is working on.

**Numbers.** With the setup timer shortened so that it fires during the test (6, 15 and 30 s), the read-only test failed 3 of 3 runs with the original message without `setupRuns: "off"`, and passed with it (15 s), at a load of about twelve per core. The playbook test passed 20 of 20 at the same load; its failure was not reproduced, its cause is read from the times in the failed thread's record.

Tests: `TestScratchHostRunsNoRealAgent`.
