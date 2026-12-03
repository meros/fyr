# V0.quiet-void-notyet: a void ask on an ended change and the owner's Not yet wait for the agent's next step instead of waking it

→ V0.95 (1), decision 0024 §5, V0.decline-reason, V0.merge-settle. *Amends V0.95 (1): "the result of an ask" is no longer Wake in these two cases.* Closes #881.

Why: both notices go through the `result` rule, which wakes. In one day on one host, 9 "Your request pr.merge on … is void: … is done. Do not ask again." notices started 8 turns under 60 s that did nothing: the same change's "merged" fact (Next) already says that end. 6 "The owner said not yet for the merge of …" notices each started a turn whose only output was "waiting", since Not yet asks the agent to wait for the owner.

(1) **Void on an ended change is Next.** A void ask whose reason is that its change ended (done, landed or later, abandoned, reverted; `decision.closed` with `done: true`) is a Next notice: the agent reads it at its next tool call or turn. A void ask for any other reason (the thread archived) still wakes.

(2) **Not yet is Next, and its head is held.** The owner's Not yet on a merge ask is a Next notice. The thread keeps the declined head per PR (`notYet`), and Fyr refuses the agent's merge ask on that head with the same sentence ("The owner said not yet for the merge of PR #N at abc1234: do not ask again on this head …"), so an agent that asks before the notice reached it hears it then, and the ask does not come back to the owner. A new head is a new ask. The owner's own message lifts it (it may be the go-ahead); another thread's message does not.

(3) **Unchanged.** Change… and a plain decline, every other void, gate close and effect result still wake.

**While the owner is typing:** nothing changes there. Both notices go to the agent only; the owner's cards, rows and composer are untouched, and fewer agent turns start under them.

(4) **Tests.** `internal/core/quietresult_test.go`: void on a merged PR is Next, void on an archived thread keeps the wake, Not yet is Next and refuses a new ask on its head but not on a new head, the owner's message lifts it and another thread's does not, Change… and a plain decline wake.
