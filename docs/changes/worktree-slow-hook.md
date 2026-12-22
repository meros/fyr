# V0.worktree-slow-hook: change_open returns the worktree once it is checked out, while the repo's post-checkout hook runs on

→ V0.change-worktree (1), (3), decision 0019. No rule change.

(1) **Why.** `git worktree add` runs the repo's post-checkout hook before it returns. A hook that hard-links node_modules from a sibling took 38 s on a loaded host. The tool call gave up, which killed git with the hook half done: the thread had a worktree with no change record, and node_modules was missing. A retry found the branch checked out and took the worktree as one Fyr had not made, so Fyr would never have removed it.

(2) **The call ends at the checkout.** Git runs beyond the tool call, for at most 15 min. The call returns when git ends, or 3 s after the checkout is complete. Git keeps the file `locked` in the worktree's git folder until the files are written and takes it away before it runs the hook; that is the signal. A hook that fails, or runs past the 15 min, does not undo the worktree.

(3) **The answer says so.** While the hook runs, change_open's answer adds that what the hook sets up may be missing for a while.

(4) **A retry gets the same worktree.** When a call ends before the checkout is complete, its error says to make the same call again. That call waits for the git that still runs, or takes the finished worktree, with `madeByFyr` and the base it had, and records the change. A call that did record its change is found by its key, as before. This is kept in memory: after a restart of fyrd the worktree reads as one that was already there.

Tests: `internal/gitwt/worktree_add_test.go`, `internal/engine/change_worktree_test.go`.
