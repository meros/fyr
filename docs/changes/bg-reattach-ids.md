# V0.bg-reattach-ids: an adopted process's background count follows its tasks

A process that fyrd adopts after a restart started its background count
(`session.bg`) from the thread's running tasks, but without their ids
(`session.bgIDs`). When such a task ended and the CLI sent no new
`background_tasks_changed` after it, `taskChanged` removed the id from an
empty set, saw no change, and left `bg` at 1 while the engine counted 0
running tasks. The count kept the idle process from stopping and read as
`thread-phantom-tasks` (`runningTasks=0 agent.bg=1`).

`attach` now seeds `bgIDs` with the ids of the thread's running tasks and
takes `bg` from them, so an end seen after the restart leaves the count as
V0.bg-count-follows-ended says.

Test: `internal/agent/bgreattach_test.go`
(`TestReattachedBackgroundCountFollowsEndedTask`).
