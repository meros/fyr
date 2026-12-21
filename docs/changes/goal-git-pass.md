# V0.goal-git-pass: the members of an unfinished goal have their branches read again, so a merge after a member settled still counts

→ V0.local-merge-landed, V0.goals-record, #35. *Amends #35: git is read after a run, on Refresh, and for goal members by this pass.*

Why: git is read when a thread's run ends. In a goal, a member often settles before its branch is merged: the lead merges it, or a Run card does. That member has no next run, so the merge is never observed and the goal row, where the owner reads progress, stays at 0 done until someone presses Refresh.

(1) **The pass.** At most every 5 minutes (`GoalGitEvery`), the clock reads git again for each member of a goal that is not finished, when that member references a host record still in flight with a folder. It is the read a run's end does without the folder's facts: whether each such branch merged or went, and the facts of the member's in-flight worktrees. One pass runs at a time, off the clock's tick.

(2) **A removed worktree.** Without the folder's facts, the thread's folder is read once, only when a record's folder is no longer a checkout, and is used when it is a checkout of the same repo (V0.local-merge-landed (3)).

(3) **Bounds.** Members of a finished goal, threads in no goal and records already ended are not read. A cold member (asleep for a week, V0.cold-threads-engine) is read when it warms. Nothing settles, ticks or wakes because of the pass alone: what it lands goes the way a run's read goes.
