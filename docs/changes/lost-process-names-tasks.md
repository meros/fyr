# V0.lost-process-names-tasks: background tasks that end with a lost agent process are named to the agent, once, with a wake

→ Amends V0.idle-exit-ends-tasks, V0.stop-ends-background. Closes #858.

**What was seen.** An agent ended its turn on background work (a test job, a wait, a dev server) and told the owner that its exit would wake the thread. The agent process then died: killed while idle during a memory stall, or ended together with other agent processes (exit 143). `process.lost` stopped the tasks and wrote one timeline line per task ("ended with the agent process", V0.idle-exit-ends-tasks), but told nobody. No exit was going to come, so the thread sat idle on its last promise until the owner asked "status?", once for 14 h. A thread whose dev server ended this way still offered its URL.

**The change.** The notice rule `task.lost` (Wake, budgeted like the other observer wakes) reads a `process.lost` reduce. When it stopped one or more running background tasks, the agent gets one notice that names each (*Your agent process ended, and your background command "make test" (task b1) … ended with the agent process before finishing: no result or exit will come from it. Start it again if that work should go on, or tell the owner what is left undone.*). It is one notice per loss: a second `process.lost` finds nothing running and says nothing.

V0.idle-exit-ends-tasks said Fyr starts nothing by itself after such a loss. That changes in one place: this wake starts the agent's next turn, so the agent decides what to restart or what to tell the owner.

**Not told.**
- A task the owner's Stop ended is already stopped (and told with `task.stopped`, V0.stop-ends-background), so the loss does not name it again.
- A restart (V0.143, `agent.restarted`) names the tasks it ended in its own note to the new process, so it gets no second notice.
- A settled or archived thread is not told and not woken: nothing waits for its work any more.
- A foreground task ends with its run, whose failure the owner already sees.

**Test.** `TestNoticeRules/task.lost` (`internal/core/feed_test.go`) fails without the rule: one waking notice that names the running background command and agent and not the stopped or foreground ones, nothing on a repeated loss, nothing for a settled or archived thread.
