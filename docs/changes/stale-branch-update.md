# V0.stale-branch-update: auto-update stale-green PR branches on auto-merge repos without a merge train

→ amends V0.fresh-ci and SPEC 8.4.

Why: under V0.fresh-ci, auto-merge refuses any PR whose green CI ran on an older main. On a repo with `scripts/merge-queue.sh`, Fyr's merge train picks up stale-green PRs automatically and posts a fresh `local/test`. On an auto-merge repo without `scripts/merge-queue.sh`, nothing updated the PR branch or woke the agent, so every concurrent PR after the first merge sat in Your move ("CI ran on an older main") until the owner manually pressed Merge.

(1) **Automatic branch update.** On an auto-merge repo that has no `scripts/merge-queue.sh` on `origin/main` on this host, Fyr refreshes an eligible stale-green PR by calling GitHub's `updatePullRequestBranch` mutation (`updateMethod: MERGE`, bound to `expectedHeadOid`), so GitHub merges `main` into the PR branch and re-runs CI on current `main`. Eligible means: an open merge ask on the PR's current head, idle thread, green checks on an older known `main` (`CIStale`, not `MainUnread`), clean merge state, not sensitive, not stacked, `BaseOpen == 0`, and no missing OAuth scope (`workflow`).

(2) **Serialized per repo.** At most one PR per repo updates and runs its refreshed CI at a time, oldest merge ask first. While another PR in the same repo is merging, about to auto-merge, updating its branch, or waiting for CI on a branch update Fyr started, later stale PRs wait queued (`Waiting to update #<N> with <base> (after #<M>)`) instead of starting parallel CI runs or pulsing Your move. Turning auto-merge off for the repo returns queued asks to Your move immediately.

(3) **Re-binding the merge ask.** Fyr records the in-flight update before calling GitHub (so a concurrent poll cannot close the merge ask with "the head moved") and, when GitHub returns the new merge commit SHA, re-binds the open merge ask to that commit, moves it to held ("Waiting for CI"), and preserves `settle: true` / `then` / `after`. When fresh CI turns green on the updated head, auto-merge lands it without a press.

(4) **Conflicts, caps, and errors.** A merge conflict during branch update marks the PR conflicting, closes the merge ask with "it conflicts with <base>" (waking the agent to rebase), drops post-merge intent, and lets the next queued PR proceed. Consecutive Fyr branch updates on one PR without an outside push are capped at 3 (`MaxBranchUpdates`); transient GitHub errors are retried at most 3 times per `(PR, head, main)`; workflow-scope refusals, already-up-to-date answers, and other permanent refusals stop after one attempt and leave the merge ask open for the owner.

(5) **Situation (`docs/INFORMATION.md`).** "Is it moving?": while Fyr updates a stale PR branch or holds a later stale PR behind an earlier one in the same repo, the thread reads `Waiting` ("Updating #N with main" / "Waiting to update #N with main (after #M)") and sends no push.
