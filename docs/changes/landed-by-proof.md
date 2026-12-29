# V0.landed-by-proof: a change whose branch landed or went stops being listed as open

→ 3.14 (observed facts, a record, following), 5.12 (`change_list`). *Amends V0.59 (3), V0.96 (1), V0.branch-landed-no-head and V0.local-repo-landed.* *Amended by V0.settled-open-changes: in a settled thread an empty branch and one squash merged under another change's PR end too, and a change that stays open says what it holds.*

**Why.** In a project whose work lands by local merges, without pull requests, `change_list {scope: project}` said 46 open changes when one was live work. Three causes kept them open:

- git was read only after a thread's run (and for goal members). A thread that settled before its branch merged or was deleted was never read again, so its record stayed working.
- A change made by `change_open` whose branch the observer never saw ahead of its base at a run's end got no host record. That happens when the work is committed and merged within one run, when the worktree moves to another branch, or when nothing is committed. Nothing ever read its branch, so it stayed working for good. 43 of the 46 were this case.
- The end test knew only ancestry. A branch rebased or cherry-picked onto main, or merged and then deleted, read as "not merged" or "gone".

Also, `change_list` counted a change the owner had marked Done as open while its phase stayed working.

**The rules.**

1. **Proof of landing.** A branch counts as merged into its base, besides the ancestry test, when git proves it:
   - **By content.** The branch is still there, `git cherry <base> <branch>` marks every commit `-`, none of those commits is empty (an empty commit matches every other), and no worktree that has the branch checked out has uncommitted changes.
   - **By the reflog.** The branch is gone, and the default branch's reflog has `merge <branch>: …` (or `merge origin/<branch>: …`) dated after the change began, at a commit that the base holds. A merge of an older branch with the same name is no proof.

   A branch that is gone with neither proof is gone, not merged.
2. **A thread's own change.** A code change with a branch, in flight, with no PR, not marked done by the owner and following no record in flight, is read by the same test. It is read in its worktree, else in the thread's folder when that folder is a checkout of the same repo. A proven merge lands it (`change.branchEnded`, source `observer:git`). A gone branch abandons it only when its thread is settled: a live thread may not have made its branch yet. The change's observed `pushed` and `clean` are dropped. The thread stays settled and keeps its `activityAt`, so the end does not bring old threads up the list.
3. **The git pass.** At most every 5 minutes, git is read again for each goal member and for each settled thread that is not archived, cold ones included, that shows a record in flight or has a change of rule 2. A cold thread is read from the store and warms only when a fact moves it. Existing records and changes are corrected by this pass: no migration is needed.
4. **Owner's Done.** `change_list`, `fyr_state`, handover and compaction do not list a change the owner marked done as open.

A change whose branch still has work that is not on main (a commit that `git cherry` marks `+`, uncommitted changes in its worktree) stays open; the owner ends it with Abandon or Done.

Tests: `TestGitEndLandedByProof`, `TestGitPassEndsSettledThreadsOwnChanges`, `TestGitPassReadsColdThreadsRecords`, `TestBranchEndedReduce`, `TestListedOpenSkipsOwnerDone`.
