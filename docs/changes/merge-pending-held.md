# V0.merge-pending-held: a merge the runner refuses only for pending CI puts its ask back to held, and the poll reads every check of a head

→ V0.136, V0.112, V0.178, 5.10. *Amends V0.136 (8) and V0.178.*

Why: a merge ask opened on a green read, the owner pressed Merge, and the runner's own read before `gh pr merge` found a check pending ("CI has not passed on <sha> yet"). V0.136 (8) took that as a failed merge: the ask closed with "Merge refused" on the card and the agent was woken to ask again, which made the owner press on a card that could not merge. It happened 3 times in a day, on one PR twice in four minutes.

The cause was a disagreement between two reads, not a race. The poll's batched GraphQL query (V0.178) read `contexts(first: 100)` of the head's check rollup. A head whose workflow ran again and again (a review job that skips while waiting for a quota, then posts its own commit status) carried 105 checks, and its one pending status came after the first 100. The poll read the PR green and opened the ask; the runner's `gh pr view` reads every page and saw it pending. The other case was a real race: on a head with 71 checks, a review job posted its first commit status, pending, a minute after the ask had opened on green, and the owner pressed after that. Fyr cannot see such a status before it is posted, so (2) is what makes the press harmless.

(1) **The poll reads every check.** The batched query also asks the rollup's `pageInfo { hasNextPage }`. A PR whose head has more checks than the page holds is left out of the batch, and the poller reads it alone with `gh pr view`, as it does a PR the batch did not return. One more call per poll, for such a PR only.

(2) **Pending is not a refusal.** When the runner refuses the merge of an ask (the owner's yes, or auto-merge, V0.102) only because CI has not passed on the asked head yet (MergeBlock's words end in `core.WaitsForCI`, "Merge waits for CI"), the ask goes back to held as in V0.136 (3): `decision.held` with the same decision id, the change reads its checks pending (the runner's read is the newer one) until the poller reads them again, and its card waits for CI (V0.136 (5)). No `effect.result`, no `merge.refused`, no `mergeable` condition, no word to the agent. When the head reads green, the ask opens again as any held ask does.

(3) **Not changed.** Every other refusal stays V0.136 (8): failed checks, a moved head (the runner refuses that before it reads CI), branch rules, GitHub's own refusal. A merge with no ask (the PR tab's Merge) is not held. The owner's press is not carried over to merge by itself on green; that would be a separate decision.

While the owner types: nothing takes focus. The card they pressed turns into the muted "Waiting for CI" line, and the ask comes back on green as a held ask does today.

Tests: `TestMergeRefusedForPendingCIIsHeldAgain`, `TestPollerReadsAPRWithMoreChecksAlone`.
