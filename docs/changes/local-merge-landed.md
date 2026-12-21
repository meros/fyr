# V0.local-merge-landed: a branch merged into its base without a PR lands by observation, and an unmerged one holds "settle when done"

→ 3.13, V0.59 (3), V0.76 (1), V0.87 (1), V0.203, V0.goal-rules. *Amends V0.76 (1) and V0.203 (2).* (issue 1151)

Why: in a project that merges work into `main` locally and pushes it, without pull requests, a goal counted no point done after a day of merged work. Three things stood in the way. `Git.End` could never call a branch that still exists merged: the guard of V0.76 (1) answered "not merged" for a branch with nothing ahead of its base, and a branch whose tip is on the base never has anything ahead, so only a deleted branch could land. When the agent said landed first, the observed end was dropped, because a thread's change takes its record's end only while it is in flight; a goal counts only a landing git or GitHub showed, so the change never counted. And once Fyr removed a pushed change's worktree, the record's folder was gone and its branch was never read again. Meanwhile "settle when done" counted only an open PR, so a thread whose branch was not merged yet settled.

(1) **The guard reads the head Fyr saw ahead.** `Git.End` takes as `lastHead` the record's newest revision, a head Fyr saw ahead of the base (never the checkout's head). The branch is merged when that head is an ancestor of the base and the branch, when it is still there, has no commit that is not on the base. A branch with no revision of its own is never merged, as before (V0.76 (1)); new commits after the merge keep it open.

(2) **An observed end confirms the agent's word.** When a record ends in the phase the agent already gave its change (landed), the change takes it as observed. An agent's landed still counts for nothing by itself, and an observed end never overrides a different phase the agent set.

(3) **A removed worktree is read in the thread's folder.** When the record's folder is no longer a checkout, the observer reads the branch in the thread's folder when that folder is a checkout of the same repo (`git worktree remove` keeps the branch).

(4) **An unmerged branch holds "settle when done".** A change with no PR that follows a host record still in flight (its branch has commits git has not shown on the base) holds the settle Rule on the work being done as an open PR does, also when the agent said landed. The owner's done, dismiss or end and the agent's abandon release it. Nothing new is settled or ticked by this change.

Not done here: git is read after a thread's run, so a branch merged after its thread's last run is seen at that thread's next run or Refresh. For the members of a goal, V0.goal-git-pass reads it again (`docs/changes/goal-git-pass.md`).
