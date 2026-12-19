# V0.local-worktree-sweep: clean idle worktrees in local-only git repositories are swept too

→ amends V0.worktree-sweep (2), (3), (5), (6); V0.change-worktree-cleanup (3) inherits V0.worktree-sweep (2).

In a local-only git repository (one with no configured remotes), `refs/remotes/` and `refs/fyr/pull/` are always empty. Under V0.worktree-sweep (2), every linked worktree in such a repository was held forever with `<N> commits not pushed`, even when it was clean and idle and its commits lived in the local repository's branches and pins. Worktrees with large regenerable build folders (such as `target/` or `node_modules/`) therefore accumulated on disk indefinitely.

(1) **Local-only check** (amends V0.worktree-sweep (2)). Before requiring HEAD to be contained in `refs/remotes/` or `refs/fyr/pull/`, Fyr checks whether the repository has any configured remotes (`git remote`). Only when `git remote` succeeds with empty output is the repository treated as local-only; any error fails closed and keeps the worktree. In a repository with one or more remotes, the existing check is unchanged. In a local-only repository, HEAD must resolve to a commit and the remote-ref requirement is skipped; every other safety invariant of V0.worktree-sweep (2) and (3) still holds verbatim:
- nothing is modified or untracked;
- every ignored file is under a regenerable build folder or ends in `.pyc`;
- the worktree is not locked (`git worktree lock`);
- no awake thread works in it or on its branch, and no live process has its working folder inside it;
- its HEAD has been idle for `WorktreeIdle` (24 h), or `DoneGrace` (1 h) for an ended Fyr-managed change;
- before `git worktree remove`, Fyr pins HEAD at `refs/fyr/worktrees/<name>-<commit>` and keeps `refs/heads/<branch>`, so `Restore` brings the worktree back when a thread works there again.

(2) **Accurate wording** (amends V0.worktree-sweep (3), (5), (6)). For a local-only repository:
- the thread line after removal says the branch is kept locally (`the branch <b> is kept locally`) or, for a detached HEAD, that its commit is pinned locally (`its commit is pinned locally`), never claiming it is on a remote;
- `Temp` carries `local: true` (`omitempty`), and Settings → Hosts → Load → Unused worktrees (desktop and phone, shared component) renders `local and clean` instead of `pushed and clean` and notes local-only repositories in its explanation text.

*Tests:* `internal/sweep`:
- `TestLocalWorktreeSweepRemovesIdleCleanWorktreesAndPinsThem`
- `TestLocalWorktreeSweepKeepsUnsafeAndFreshWorktrees`
- `TestLocalWorktreeSweepRestoreMakesRemovedWorktreeAgain`
- `TestLocalWorktreeSweepManualRemove`
- `TestWorktreeSafeFailsClosedWhenGitRemoteFails`

`web/test/leftovers.test.ts` and `web/test/layout.e2e.mjs` (`V0.176 desktop`, `V0.176 phone`).
