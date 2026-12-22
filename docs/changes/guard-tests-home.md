# V0.guard-tests-home: the guard's policy tests live in internal/guard, and its slots tick file is named for what it holds

No rule change. Files only; no behaviour change.

(1) `internal/guard/sweep.go` is `internal/guard/tick_slots.go` (and its test `tick_slots_test.go`): it holds the slots' side of the guard's tick (the idle sweep, the heavier-than-predicted notice, the gate's hold, the budget's step), beside `tick_freeze.go`, `tick_gate.go` and the other `tick_*.go` files. The name no longer reads like `internal/sweep` (temp files, worktrees, leftovers).

(2) The tests in `internal/slots` that call only the guard's policy (`guard.Decide`, `guard.DecideWith`, `guard.AIMD`, `guard.EASY`) and no pool move to `internal/guard`: `decide_rules_test.go` (the rules and the resource named in why), `undeclared_test.go` (a flagged thread's use in admission), `aimd_test.go` (the budget per resource and the configured reserve) and `easy_test.go` (backfill's promise). The pool's tests stay in `internal/slots`. The test bodies are unchanged.
