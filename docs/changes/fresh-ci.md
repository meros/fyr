# V0.fresh-ci: auto-merge needs a green that tested the PR on the current main

→ amends V0.102 (auto-merge), V0.merge-train and SPEC 8.4.

Why: auto-merge approved a PR on any green check of its head. A pull_request run tests the PR merged with main as main was when the run was created; once main moves, that green says nothing about the tree the merge makes. A PR that moved a type to another package merged on such a green after another PR that used the type had landed, and main stopped building. GitHub's merge state did not see it, because the textual merge was clean.

(1) **Fresh.** Auto-merge approves a merge ask only when a green on the PR's head saw the main it lands on now. Fresh is one of: (a) a merge train's `local/test`, whose description names the main the train was built on (`passed in merge train <sha> on main <sha> …`), equal to main's tip now; (b) every green `pull_request` run on the head was created at or after main's tip was committed. A run checks out the merge ref GitHub made when the run was created, and a re-run keeps that ref, so re-running a run never refreshes it. A `local/test` from `scripts/ci-local.sh` tests the head alone and names no main, so it is not fresh. Unknown is not fresh: a read that cannot see main (`gh pr view`) holds auto-merge until the batched read sees it. The rule does not apply to a PR whose checks are not green, a stacked PR, or a repo without CI.

(2) **Read.** The poll's batched query (V0.178) reads the default branch's tip and its commit time once per repo, each CheckRun's workflow run (`event`, `createdAt`), each status's description, and a merge commit's first parent. No new call, no per-PR poll.

(3) **Stale.** A merge ask whose green is stale is not approved. In a repo with the gate script, it joins the next merge train (8.4) by itself: it needs no pile-up, the train tests it on today's main, and the train's green, which names that main, is fresh. It is tried again each time main moves to a new tip. A repo without the gate script waits for the owner, or for a push that runs CI again.

(4) **A passed train.** Its members merge in order, and main then moves only by those merges. Fyr walks back from main through the merge commits of the members before a member (each one's first parent is main before it) to the main the train was built on; when that walk holds, the member is fresh on the current main, and it merges. Any other move of main makes it stale, and it goes to the next train.

(5) **The owner.** The owner's own press is never held. The merge card and the change card say "CI ran on an older main: Fyr does not merge it by itself until CI passes on current main", the same on desktop and phone. The line is part of the card and appears with it; it takes no focus and changes nothing the owner types. While a merge train holds a stale ask in an auto-merge repo, or has just passed it, the ask is Fyr's to merge and does not wait on the owner.

*Amended by V0.stale-branch-update: on an auto-merge repo without `scripts/merge-queue.sh`, Fyr updates stale-green PR branches with `main` one at a time per repo, re-binds the open merge ask to the merge commit it created, and closes the ask to wake the agent on a conflict.*
