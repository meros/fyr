# V0.settled-open-changes: a change left in a settled thread ends when its branch is empty or was squash merged, and never reads as work going on

→ 3.14 (observed facts, following), 5.12 (`change_list`), 13.7. *Amends V0.landed-by-proof.* (issue 1301)

**Why.** After V0.landed-by-proof, a settled thread's change ends on a proven merge or a branch that is gone. Two ends are neither:

- **Nothing was ever committed.** `change_open` made the branch, the thread settled without a commit, and Fyr removed the clean worktree. The branch stays, with nothing beyond its base.
- **Squash merged under another PR.** The thread worked on a branch whose PR another thread, or another host, opened. A squash of several commits leaves no commit on main that `git cherry` matches, and no change of the host has the PR.

Such changes stayed "working" for weeks. An agent that read the list reported work that nobody did.

**Situation (`docs/INFORMATION.md`): Is it moving?** The words about a change that stays open answer it: nobody works on it, and this is what it holds.

**The rules.** They hold in the git pass, for the changes of settled threads. A host record counts only when every thread that shows it is settled. A live thread's branch is never ended by what it holds: it may be a moment old.

1. **An empty branch is abandoned.** Nothing beyond its base, on the branch or on origin's copy of it, and nothing in a worktree: no changed or new file in a worktree that has the branch, and in the change's own worktree, when it left the branch, no changed file and no commit that is on no branch.
2. **A branch whose tip is the head of a merged PR of its repo lands**, with the same test of the worktrees. A PR any thread's change has answers first. For the rest the pass makes one GraphQL query, for all repos and at most 50 branches, in the poller's budget. A tip no merged PR has is asked about again after a day, and after an hour when the read failed.
3. **What cannot be read ends nothing**: a base git does not know, a worktree whose status fails, a git that hangs. A worktree whose folder is gone holds nothing.
4. **A change that stays open says so.** The pass sets `pushed` and `clean` on a settled thread's change that no record follows. `change_list`, `fyr_state` and `workspace` say "open, thread settled" and what it holds: "5 files changed, not committed", "4 commits not pushed", "pushed, not merged". The change's card says "open, thread settled" in its head. On the board, Show settled lists these under Left in settled threads, not under Working, and Untouched for 3 days adds the same words. Desktop and phone share the components.
5. **A late fact is no news.** The thread stays settled and keeps its place, also when the end comes through a host record. Nothing is deleted: the branch stays, and a worktree goes only by the rules it had.

Tests: `TestGitLeft`, `TestMergedHeadsOneQuery`, `TestGitPassAbandonsEmptyBranches`, `TestGitPassLandsMergedHeads`, `TestGitPassEndsLeftRecords`, `TestChangeLineOfSettledThread`, `web/test/board.test.ts`.
