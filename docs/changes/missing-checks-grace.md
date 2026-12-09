# V0.missing-checks-grace: a merge ask blocked only by unreported required checks waits briefly before closing

→ V0.136, V0.112, 5.10. *Amends V0.136 (1) and (7).* Closes #930.

Why: after a push and a held merge ask, one fast status check can pass before slower required GitHub Actions workflows register their check runs. `github.Summarize` returns `ChecksPending` only when zero checks have reported (V0.112); once that single fast check passes, `Summarize` returns `ChecksPass` while GitHub reads the PR as `BLOCKED` and `fromView` lists the still-queuing required workflows in `MissingChecks`. `mergeGate` entered `case "BLOCKED"` and closed the held ask immediately (~60 s after the push) with `"a required check has not reported"`. Seeing that refusal, an agent pushed an empty commit to re-trigger CI, cancelling the real workflows that had just started and wasting a full CI cycle.

(1) **Grace period for `MissingChecks` alone.** `MissingChecksGrace` is 3 minutes. When `mergeGate` sees a `BLOCKED` PR with non-empty `MissingChecks` and no other known blocker (no failed checks, no conflict, not draft or behind, not stacked, no `CHANGES_REQUESTED`, no missing review or approval, and no required unresolved review threads), it returns `gateWait` with `"Waiting for CI: required checks have not reported yet"` while the PR snapshot's `CheckedAt` is before `d.CreatedAt + MissingChecksGrace` (when both timestamps are set). Comparing `CheckedAt` against `d.CreatedAt + MissingChecksGrace` guarantees a fresh GitHub read after the grace period before closing, so a stale snapshot from within the grace window never closes the ask prematurely, and keeps `mergeGate` pure of wall-clock time between reduces.

(2) **Close after grace expires.** Once a PR read with `CheckedAt >= d.CreatedAt + MissingChecksGrace` still shows `MissingChecks`, `mergeGate` closes the ask with `"a required check has not reported on <sha>: <names>"` and its existing next step, so workflows that genuinely never run on a commit are still reported promptly.

(3) **Never open, never delay real blockers.** `mergeGate` never returns `gateOpen` while `MissingChecks` is non-empty. Failed checks, conflicts, drafts, behind-base, stacked PRs, requested changes, required reviews/approvals, and required unresolved review threads still close immediately with no grace period.

Tests: `TestMissingChecksGraceWaitsThenCloses`, `TestMissingChecksGraceDoesNotDelayOtherBlockers`, `TestMissingChecksNeverOpens`, `TestBlockedMergeAskTellsTheAgentTheRule`.
