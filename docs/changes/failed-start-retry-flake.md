# V0.failed-start-retry-flake: TestFailedStartRetriesUnderPressure ends its first start with the pressure signal, not with a budget the retry must also fit in

→ V0.153 (the retry of a failed start). A test only. No rule change.

**The flake.** `TestFailedStartRetriesUnderPressure` failed once in a full run of `./internal/engine` at a load average of about 40, with `initialize: context deadline exceeded`.

**The cause, in the test.** To make the first start fail, the test gave every start 200 ms (`InitTimeout`) + 600 ms (`PressureMaxWait`) of wall time. The retry had the same 800 ms to start a process and answer, and the retries as a whole had 600 ms. A healthy start slower than that failed the thread. The test also changed the fake's delay as soon as the thread said it waited, which on a slow host could be before the first process had read it: then the first start succeeded and the test passed without any retry.

**The code is right.** It does try again a start that fails under pressure. It gives up only after `PressureMaxWait`, 15 minutes in production, and there no healthy start comes near that.

1. The first start hangs, and a one-time lull in the fake pressure ends it past `InitTimeout`. The start fails with the same deadline error, the pressure is back when the engine asks whether to try again, and only then does the fake answer at once. `PressureMaxWait` is a minute, and no longer has to be short for the test to work.
2. The test checks that the first start did fail.
3. `TestInitializeGivesUpUnderPressure` (`internal/agent/pressure_test.go`) keeps what the short budget also proved: under pressure a start gives up after `InitTimeout` + `PressureMaxWait`, with an error that is tried again.

**Numbers.** 12 busy loops did not reproduce it (50 of 50 passed). With every fake agent process started 1 s late, the old test failed 3 of 3, with the reported error; the new one passed 20 of 20.
