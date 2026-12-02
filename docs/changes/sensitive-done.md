# V0.sensitive-done: a sensitive merge ask shows to the owner only after the agent did its precondition and said so in `args.done`

→ V0.sensitive-pr (a merge marked sensitive), V0.136 (the merge ask waits for CI). Closes #861.

(1) **The cause.** `args.sensitive` only made a merge stricter at the press: the card showed the reason in red and Fyr never merged it by itself. Nothing asked whether the reason's precondition had been done. A production promotion marked "take a DB backup first" reached the owner, was merged, and the backup was asked for and run only after the press.

(2) **The rule.** A merge ask the agent marked sensitive, by `args.sensitive` or by the mark its change keeps from an earlier ask, also needs `args.done`: what the agent did for the precondition and its proof (for example "DB backup taken: Run card r_12 exited 0"). Without it `canRequest` refuses the ask (`checkSensitiveDone`), no card opens, the change does not take the mark, and the reply names the next step: do the precondition first, with a run_request when the owner must run it, then ask again with `done`. Fyr trims `done` to one line of at most 300 characters. A PR with only the GitHub label "sensitive" keeps V0.sensitive-pr as it was, and a merge ask that is not sensitive is unchanged.

(3) **The card.** The docked merge card (desktop and phone share `EffectBody`) and the Merge dialog show the red reason and, under it, "Done first: <done>".

(4) **The agent's words.** The change_request description names `done` and when to give it.

Tests: `internal/core/sensitive_test.go` (TestSensitiveAskNeedsDone, TestSensitiveLabelOrPlainAskNeedsNoDone), `web/test/sensitive.test.ts` (the card carries the done line).
