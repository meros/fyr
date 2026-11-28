# V0.merge-settle: a merge ask can carry the agent's "nothing is left after this lands", so the landed merge settles the thread without waking the agent

→ V0.settle-request, V0.203, V0.136, V0.102, SPEC 5.12, 7.6. Closes #757.

Why: when a PR is an agent's last work, the merge's success notice ("Your change_request pr.merge on … succeeded", Urgency Wake) started a run whose only job was to call `settle_request` and repeat the summary. The agent could not say earlier that nothing was left: `settle_request` settles only once no PR is open, and a merge does not settle by default (7.6). In one day about one run in eight was such a wake, each reloading a cold context for a few seconds of work.

(1) **The word.** `change_request {change, ask: "merge", settle: true}`. The engine reads the project's *Agent says done* at the ask, as `settle_request` does, and the change keeps `settleOnLand {at, why, auto}`; `why` is "PR #N merged". `settle` with any other ask is refused. Without it nothing changes.

(2) **The landing.** After every reduce, a change whose PR merged (phase landed, or the PR read MERGED) with the word does what `settle_request` would do then: **Settle** arms "settle when done" as the agent's (V0.203: the thread settles once it is idle, nothing waits for the owner and no PR is open; not on a pinned thread, V0.106); **Ask me** shows the Settle chip with the why and never settles without the owner's press. The word is then gone, and the event `settle.onLand` records it.

(3) **No wake for the success.** The result of a merge Fyr ran for a change with the word (the agent's ask approved by the owner or by the repo's auto-merge setting, or the owner's press) is queued as a Next notice: the agent reads it in its next turn, if one comes, and is not woken for it.

(4) **Dropped.** After every reduce, the word goes when the change has neither an open or held merge ask nor a merge in flight (V0.merge-in-flight) and has not landed: a refused or failed merge, the owner's decline, a void ask, an ask the gate closed (red CI, a review asking for changes, a conflict, a moved head). Those notices wake the agent as before. The owner's message drops it too, as it clears the agent's `settle_request`.

(5) **The agent.** The Fyr prompt's merge paragraph and the `change_request` description tell the agent to give `settle: true` when the PR is its last work; the tool's reply says Fyr acts as if it called `settle_request` at the landing.

Not changed: who approves a merge, the default (no settle unless the agent said so), Ask me's need for the owner's press.

(6) **Tests.** `internal/core/settleonland_test.go` (no wake and the chip under Ask me, settles under Settle, the default still wakes and never settles, a failed merge wakes and drops, a decline and red CI drop, settle only with merge), `internal/engine/merge_settle_test.go` (the tool stores the word with the project's setting).
