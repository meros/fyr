# V0.thread-milestones: the thread's log says what happened to the work: a merge asked, merged, a stage reached, CI moved, the owner's choice

→ V0.21 (7), V0.41, V0.136, V0.ask-tool, V0.merge-then-stage, SPEC 5.14, 10.

Why: after a merge the log showed a bare "Done" (the merge's `effect.result` has no text when `gh pr merge` prints nothing), and nothing after it: the facts Fyr tells the agent ("PR #12: merged", "Deploy to dev on PR #12: succeeded", "CI on PR #12: failed") are `[Fyr]` lines, hidden unless tool details are on, and a notice that goes with a tool call is never in the log at all. A merge ask the gate held back read "Answered: Not asked: …", as if the owner had answered. The owner could not tell from the thread what had happened.

(1) **Milestone lines.** A new conversation item, the milestone: one line in ink on a pill (not the muted work line), with its whole text one press away when there is more. It is an outcome (V0.41): never folded into the agent's work. Desktop and phone share the component; the phone gives a milestone that opens the 44 px touch size.

(2) **Merges.** A merge ask the owner sees (`decision.opened` for `pr.merge`) reads "Asked you to merge PR #12 · <title>", once per ask (an ask opens again after CI runs again). A merge's result reads "Merged PR #12 · <title>", with "(auto-merge)" when Fyr approved the ask itself, and the next step the agent named: "the agent checks it on dev next" (V0.merge-then-stage) or "the thread settles once it lands" (V0.merge-settle). A failed merge reads "Merging PR #12 failed: <GitHub's first line>", a declined one "You did not merge PR #12: <why>". Any other effect result with no text names its action ("cache.clear: done"), never a bare "Done".

(3) **The owner's choices.** An answered question card (V0.ask-tool) reads "You chose: <choice> · <choice>"; a skipped question is left out; the questions with their answers are one press away. An auto-approval reads as Fyr's own line. Fyr's own closes are not answers: a merge ask the gate held back (V0.136) is a Fyr note "merge ask not shown yet: <reason>", a void ask "dropped an ask: <reason>" (none when the change ended: its own line says that), and a replaced or withdrawn ask has no line.

(4) **Facts.** The host records a `milestone {text, ok, change, phase?}` event in the thread for each notice of the rules `fact.blocks`, `fact.moves` and `record` that it tells the agent (after the dedupe of V0.95 (2), so each is said once per head): what the agent hears, the owner sees. A blocking fact (CI failed, a conflict, changes requested, a stage failed) reads as a failure. The fact "merged" has no line of its own when the merge's result already has one.

Not changed: what the agent is told, when it is woken, the decision cards, tool details.

(5) **Tests.** `web/test/milestones.test.ts` (a merge asked once, merged with its next step, the host's merged fact not said twice; auto-merge, a failed and a declined merge; the owner's choices with a skipped one; a milestone never folds), `internal/core/feed_test.go` `TestFactMilestones` (CI failed, not said again, passed, merged).
