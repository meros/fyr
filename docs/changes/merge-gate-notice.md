# V0.merge-gate-notice: drop stale queued merge-gate notices on re-ask and stop repeating "ask again"

→ V0.136 (3), (4), (7), SPEC 5.10. (#1112)

Why: when an agent pushed a new commit mid-turn while a held merge ask existed on the old head, Fyr closed the old ask (`the head moved to <sha>`) and queued a waking gate-close notice. Seconds later in the same turn, the agent submitted a new merge ask for the new head, yet the stale gate-close notice remained in `Thread.Feed.Queue` and woke the agent once the turn ended for a wasted turn. Separately, gate-close `next` strings that already said `"ask again"` (`head moved` and unresolved review threads) were wrapped in `"; then ask again, and Fyr shows the ask when the PR can merge."` (and `"; then ask again"` on immediate refusal), repeating `"ask again"` twice.

(1) **Drop stale gate-close notices on re-ask.** When `openMergeAsk` records a new held (`decision.held`) or open (`decision.opened`) `pr.merge` ask, it removes any queued merge-gate close notice for that same change or PR from `Thread.Feed.Queue`. Other queued notices for the same change (facts, owner declines, refused merges), gate-close notices for other PRs in the same thread, and `"the head moved"` wakes when no new merge ask has been submitted (such as an external push) are untouched.

(2) **No duplicated "ask again".** `mergeGateNext` formats a gate-close `next` step once for both `resultNotices` and `openMergeAsk` refusals: a self-contained `next` (already containing `"ask again"` or starting with `"nothing"`) is used as is without appending `"; then ask again..."`, and the unresolved review threads step in `blockedWhy` omits the redundant trailing `", and ask again"`.

(3) **Tests.** `TestMergeAskDropsStaleGateNotice` and `TestMergeGateCloseDoesNotRepeatAskAgain` in `internal/core/mergeask_test.go`.
