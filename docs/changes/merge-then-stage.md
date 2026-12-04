# V0.merge-then-stage: a merge ask can name the stage the agent waits for, so the merge's success does not wake it and the stage does

→ V0.merge-settle, V0.project-playbook, V0.66, SPEC 5.12, 7.6. Closes #888.

Why: after a merge, an agent whose next step is a check on a deploy stage was woken by the merge's success notice ("Your change_request pr.merge on … succeeded", Urgency Wake) only to say "merged, it reaches the stage in about 20 minutes" and, half the time, to arm `watch {condition deploy:<stage> ok}`. In one day about twenty such runs of 2 to 13 s each did nothing else. The agent had no way to say at the ask "after this lands I wait for stage X", as `settle: true` (V0.merge-settle) says "nothing is left".

(1) **The word.** `change_request {change, ask: "merge", then: "<stage>"}`, where the stage is one of the project's playbook stages. The engine checks the name against the playbook and refuses an unknown one with the list of stages; it reads the stage's condition (`deploy:<stage>`, or `deploy` for a live stage, as `StageReached` does). `then` with any other ask, or together with `settle: true`, is refused: the one says nothing is left, the other that a check is. The change keeps `thenOnLand {at, stage, type}`. Without `then` nothing changes.

(2) **No wake for the success.** The result of a merge Fyr ran for a change with the word is queued as a Next notice, as with `settle: true`, and says that Fyr wakes the agent at the stage.

(3) **The landing arms the wait.** After every reduce (the `settle.land` step), a change whose PR merged with the word gets a watch of the agent's (`then_<change>`, then notify), which holds when the stage's condition is ok, when it fails, or after one hour from the landing, whichever comes first: the agent is woken once, by the watch. The playbook records no stage's usual time yet, so the bound is the hour. The watch is an ordinary agent watch: the thread shows it as what it waits for, and the agent may cancel it. The word is then gone, and the event `then.onLand` records it.

(4) **Dropped.** The word drops exactly when V0.merge-settle's does: a refused or failed merge, the owner's decline, a void ask, an ask the gate closed. Those notices wake the agent as before. The owner's message does not drop it: the owner's message means more work, not that the wait is over.

(5) **The agent.** The Fyr prompt's merge paragraph and the `change_request` description tell the agent to give `then` when its next step after the merge is a check on a stage; the tool's reply says Fyr wakes it there.

Not changed: who approves a merge, auto-merge, the notice of a stage that failed (it still wakes), the default.

(6) **Tests.** `internal/core/thenonland_test.go` (no wake on success, the watch armed at the landing, it wakes on the stage's ok, on its failure and at the hour, a failed merge wakes and drops, `then` only with merge and not with settle), `internal/engine/merge_then_test.go` (the tool checks the stage against the playbook and stores the word).
