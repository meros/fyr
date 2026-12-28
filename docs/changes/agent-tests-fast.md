# V0.agent-tests-fast: the agent package's tests no longer wait out the shutdown's grace

No rule change.

**Why.** `internal/agent` was the slowest Go package: about 41 s in every run that did not come from Go's cache, on a developer's host and on the runner. 40 of them were eight waits of 5 s. The stub that stands for an adopted process in the tests never ended its event stream when its pipe closed, as the real adapters do, so each test's `StopAll` waited its whole grace for a reader that could not end.

1. **The stub's session ends with its pipe:** when the process exits, or when fyrd lets go of it.
2. **The tests stop the manager first and the process after it**, in one helper, so the process's end is not read as a crash.

No test was dropped or weakened, and nothing outside the tests changed. The package takes about 2 s.

*Tests:* `internal/agent/agy_test.go`, `adoptedtool_test.go`, `bgreattach_test.go`.
