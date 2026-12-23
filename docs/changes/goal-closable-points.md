# V0.goal-closable-points: a goal's points are ones a fact can close, and the lead hears once which points have nothing behind them

→ amends SPEC 3.19 (the points, finishing). Issue #1152.

*Amended by V0.goal-progress: the line to the lead also names points whose threads all settled with no landing Fyr saw.*

A lead wrote points no fact could close ("audited", "ongoing fixes land", "zero stalls across a week"), and left the changes that did the work unlinked. The bar then disagreed with the lead, and the owner asked "done?" in the thread and finished the goal on the lead's word.

1. **What the lead is asked for.** The line that asks a lead for the points says: each point is closed by a change Fyr sees merge, or is the owner's check; a check is judged when the work ends, not after a period; an audit is a check or the lead's own PR; the list is finite.
2. **Points with nothing behind them.** A point that is not a check and has no change and no thread linked (`GoalUnlinked`) can never be done by a fact. When the lead asks to settle, is settled or offers to settle, or when every other point that is not a check is done and no member moves, the host tells the lead once (`goal.unlinked`, stamped `unlinkedTold` on the goal) which points, and the two ways out: link the change that did it (`goal {point, change}`), or rewrite it as a check. A point the owner wrote is theirs to change: the lead asks them.
3. **Not built:** no card for the owner, and nothing an agent may do to an owner's point changes: it still cannot tick, finish or remove one.

Tests: `internal/core/goal_test.go` (`TestGoalUnlinkedPoints`: when it tells, what it names, once).
