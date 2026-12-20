# V0.goal-rules-client: the switches of a goal's rules, and what was done by them, on the goal's page

→ step 3 of decision 0050, second part; amends SPEC 13.6b. Builds on V0.goal-rules and V0.goals-client.

The host has the three rules since V0.goal-rules, but nothing in a client could turn one on.

1. **What this goal may do alone**: one switch each for settle, restart and hold, off until the owner presses it. Each says in one line when it acts. Under them stands what is always the owner's: merges, questions, tool approvals, production, root, and anything sent under their name.
2. **Without you**: what Fyr did by the rules, newest first, from the host's `acts`. A line opens its thread; a settle has Undo while the thread is still settled by it. A held push has no line, because nothing was done.
3. **The thread says it too**: `goal.settled` and `goal.restarted` are one line each in its log, with the agent's reason or how the run stopped a press away.
4. **Nothing moves by itself (U26).** The two sections are last on the page, the list below the switches, so a new line can push nothing. One that comes while the page is open waits behind "Show N new". No switch moves without a press, except to show what the owner pressed on another device.

There is no switch for moving the main branch forward: the host has no such rule (V0.goal-rules, 6).

Tests: `web/test/goals.test.ts`, `web/test/milestones.test.ts`, the layout test's goals section (both fronts).
