# V0.stacked-merge-ask: a merge ask on a PR whose base is another open PR's head is not asked

→ V0.136, V0.98 (1), V0.102, 5.10. *Amends V0.136 (1): one more reason the gate closes.*

Why: a stacked PR (its base is the head branch of another open PR) passed the merge gate as soon as its CI was green, and the repo's auto-merge setting then merged it into the parent's branch instead of the default branch. Agents had meant the default branch every time; each then rewrote the parent PR, asked again and waited for another CI round. `PR.Stacked` is only read after the merge, so nothing held the ask before it.

(1) **The fact.** When the poller reports an open PR, the host looks for another open PR that Fyr tracks (the PR of a change in flight, in any thread that is not archived) in the same repo whose head branch is this PR's base. The PR snapshot carries its number as `baseOpen` (0: none). No new GitHub read: the base and the heads are in the reads Fyr already makes.

(2) **The gate.** `mergeGate` closes such an ask, at the ask and after every reduce, with "Not asked: its base <branch> is still open as #N", and the next step "ask to merge #N first; when it lands, GitHub retargets this PR to the default branch (or gh pr edit --base <default branch>); then ask again". A closed ask is never approved by auto-merge.

(3) **Not changed.** A PR into a release or another long-lived branch that no open tracked PR has as its head merges into its base as before. A PR whose parent was merged or closed is read again by the poller, which clears `baseOpen`.

The PR snapshot gains the field `baseOpen`, so the wire fixture `internal/api/testdata/change-view.json` gains it too.

Tests: `TestMergeAskOnStackedPRIsNotAsked` (core), `TestPRWatchMarksAnOpenBase` (engine), `TestChangeViewWire`.
