# V0.local-repo-landed: a worktree change lands with its branch in a repo with no remote, or one that got a remote later

→ 3.13, 3.14, V0.59 (3), V0.87 (1), V0.local-merge-landed, decision 0052 ("Left for later slices": the git adapter). *Amends V0.87 (1).* *Amended by V0.landed-by-proof: a thread's change that no record follows is read by the same test, and lands on proof or is abandoned once its thread settled and its branch is gone.*

Why: on one host 64 code changes in 51 threads stayed `working` with no PR, although the agents said their branches were merged and pushed. Two causes, neither in `Git.End` (V0.local-merge-landed fixed that one):

- A change opened with `change_open {workspace: true}` names its repo as `MakeWorktree` read it then: the main checkout's folder when the repo had no `origin`, with the base `HEAD`. Once a remote was added, the observer named the same repo `host/owner/name`, so the change's repo target no longer matched its record's, the change never followed the record, and the record landed without it.
- In a repo with no remote at all, `GitFacts` found no base (only `origin/*` were tried), so a branch never counted as ahead and no record was ever made: nothing could land.

(1) **A repo with no remote lands on its local main.** `GitFacts` names such a repo by its main checkout (the same in each worktree, as `MakeWorktree` does), reads its branches against the local `main` or `master`, which is its default branch, and counts nothing as unpushed (there is nowhere to push). `Git.End` reads a branch against those too when the base is empty or `HEAD`. A branch merged into the local main by anyone (the agent, a Run card, another thread) lands its change at the thread's next git read, as V0.local-merge-landed reads it.

(2) **A change follows the record of its own worktree.** A change in flight follows a record on its branch when both are in the same worktree, also when their repo names differ; following, it takes the record's repo in place of the one it named its workspace's repo by. A change in another checkout does not follow.

(3) **A change stuck before this lands.** A change that never followed the record of its worktree while that record landed (an in-flight change with no PR and no record, in the record's worktree on its branch, opened before the record landed) takes the landing at the thread's next git read (a run, Refresh, the goal pass). A change opened after the landing is new work and stays.

A push straight to the default branch still makes no record (V0.105 (2)): it is not a branch to land. An open change whose branch was merged into the default branch lands by (1) to (3); work pushed with no branch of its own is delivered with `settle_request {kind: "pushed", ref}` (V0.delivered). The agent's prompt for a repo with no GitHub remote (V0.delivered) already says Fyr reads a change as landed once it is on the base branch: this makes it true.

Not done here: a change in a repo with no remote whose branch was merged before this shipped and that never had a record stays `working`: Fyr never saw a commit of it ahead, so it cannot tell its work from a branch made and left. The owner ends it (Done).
