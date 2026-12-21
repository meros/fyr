# V0.settle-auto-merged: an agent's settle_request settles by itself only a thread whose work is merged

→ V0.settle-request (3), V0.merge-settle.

*Amended by V0.delivered (decision 0052): merged work is one kind of delivery; every kind settles by itself on a project set to settle, an answer once the owner has read it, and open-ended or paused work does not call.*

(1) **The rule.** On a project whose *Agent says done* is **Settle** (`agentSettle: "auto"`), `settle_request` arms "settle when done" only when the thread's work is merged: one of its changes landed (or its PR merged) and was not abandoned or reverted, and no PR of the thread is still open (`core.EndsInMergedWork`). Any other thread (a question answered, research, a cancel, a pause, work handed to someone else) gets the Settle chip with the agent's why, as on a project that asks. A thread that did not end in merged work never leaves the inbox without the owner's press.

(2) **Unchanged.** A merge ask with `settle: true` (V0.merge-settle) settles at the landing by the project's setting, since that is merged work by definition. An `in: "new"` chip with `settle: true` (V0.offer-new-settle) is the owner's own press and keeps its behaviour. A project that asks is unchanged.

(3) **Words.** The project's *Agent says done* line, `settle_request`'s description and the agent prompt say that only merged work settles by itself.

(4) **Tests.** `internal/core/settle_auto_merged_test.go` (no change, open, closed, merged, live, merged with another PR open), `internal/engine/settle_request_test.go` (a thread with nothing merged gets the chip on an auto project; one with a landed change settles).
