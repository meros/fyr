# V0.stop-background-test-flake: TestStopNamesTheBackgroundAgentsItEnded waits for the task's notification summary before reading its ended timeline line

→ V0.task-end-once, V0.stop-ends-background, V0.fix-flakes.

(1) **The cause.** `V0.task-end-once` intentionally handles a background task's end in two observations: `task_updated` updates `Thread.Tasks` (`Status: stopped`), drops the task from `bgIDs`, and queues the `ByStop` notice immediately, while deferring the summary-less `"ended"` timeline event for `TaskEndGrace` (2 s); the immediately following `task_notification` cancels that fallback, records `Task.Summary`, and commits the single `"kind":"ended"` timeline event atomically with the thread state. When `V0.task-end-once` added the `ended task events == 1` assertion to `TestStopNamesTheBackgroundAgentsItEnded`, the test's `h.wait` still returned as soon as `k.Status != core.TaskRunning` (the `task_updated` commit), before `task_notification` ran `Engine.Apply`. Under parallel CPU and SQLite load, `eventsText(h, id, "task")` read the event log in that window and saw 0 ended events. Production task-end ordering is right; the race was only in the test's wait predicate.

(2) **The fix.** `TestStopNamesTheBackgroundAgentsItEnded` now waits until `ag2` has both `k.Status != core.TaskRunning` and `k.Summary != ""` (which only arrives with `task_notification`, in the same store transaction as the `"kind":"ended"` event). It then checks that there is no `"status":"killed"` event and that there is exactly one `"kind":"ended"` event carrying `"summary":"Audit sources"`.

(3) **Numbers.** Before: `go test -count=50 -run TestStopNamesTheBackgroundAgentsItEnded ./internal/engine` passed alone and under single-process busy loops, and failed in 3 of 16 parallel `-count=50` workers (800 runs) with `ended task events = 0, want 1`. After: all 800 parallel runs (16 workers × 50) and `-count=50` beside 16 busy loops pass.

Tests: `internal/engine/stopbackground_test.go` (`TestStopNamesTheBackgroundAgentsItEnded`).
