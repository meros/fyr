# V0.goal-rules: a goal has switches for what Fyr may do alone in it, off until the owner turns them on

→ step 3 of decision 0050; amends SPEC 3.19, 5.2, V0.settle-auto-merged (inside a goal only), V0.54 (pushes). The first of two changes: this one is the host's and the front's part; the switches and the lines on the goal page follow.

A large share of the owner's presses changed nothing: settling threads that were finished, restarting ones a crash or a reboot had stopped. The answer was always the same, but only the owner can say so, and only for work they know.

1. **`goal.rule {id, rule, on}`**, the owner's alone (a row of the rights table, and the kind takes no other sender). A rule covers what happens after it is turned on and ends with the switch, the goal, or the thread leaving.
2. **`settle`** settles a member on its agent's `settle_request` once nothing of it waits for the owner, no PR is open and nothing runs. The ask keeps which goal's rule covered it, so an ask from before the rule, or one that lost it, stays a chip. The lead and a pinned thread never settle this way. A merge ask with `settle: true` keeps following the project's setting.
3. **`restart`** starts a member again, once, when its process died during a run or Fyr's restart ended it. Not when the last words may name a sign-in, the quota or the provider, when a message was lost unread, when something was open for the owner, or without a session to resume.
4. **`hold`** sends no push for the members. The goal pushes when it comes to stand still, and a failed production deploy pushes whatever state its thread is in.
5. **The act and its line are one write.** The acts are kept on the thread (`goalActs`) and collected by the goal's view, so none is lost between two records, and a cold thread keeps its own.
6. **Not built: moving main forward.** Fyr observes no check of a commit in a project without pull requests. Decision 0050 says what it would take.

Tests: `internal/core/goalrules_test.go` (each rule's yes and no cases, who may set one), `internal/engine/goalrules_test.go` (an agent's input and tool are refused; settle, undo; a host restart), `internal/front/notifygoal_test.go` (held, still, the deploy, the quiet summary), `internal/agent/closing_test.go` (an agent that dies while fyrd stops).
