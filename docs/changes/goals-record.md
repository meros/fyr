# V0.goals-record: a goal, a level above threads, is a record of the host

→ step 2 of decision 0050; adds SPEC 3.19; amends 3 (records), 5.1 to 5.3, 5.12 (`thread_new`, `goal`). The first of two changes: this one is the host's part and shows nothing in the clients.

Work that the owner thinks of as one thing is often many threads, and nothing in Fyr held it together: each thread was a row to read and a thing to finish. Grouping by lineage does not work, because threads started in the same place are often unrelated.

1. **The record** (`core.Goal`, table `goals`): a title, a lead, its threads and its points. A thread is in at most one open goal. Every change goes through `ReduceGoal`.
2. **A point's state comes from facts**: merged changes and the threads' attention. It is worked out when read (`PointStates`), never stored, and no agent can tick a point or finish a goal. An agent's own report that a change landed does not count.
3. **A thread linked to one point brings its pull requests.** With only explicit links a point whose thread did all its work would stay open until somebody linked each change. A thread linked to two points brings them to neither.
4. **An abandoned change does not hold a point open**; a reverted one does.
5. **The owner's own check** is done by their tick alone. One with no work linked to it waits until the rest of the goal is done, so a draft never puts a new goal in Your move.
6. **The owner's words are kept** (5.2). An agent cannot edit or remove a point the owner wrote, a check or what the owner ticked, write a removed point again, or take a link off.
7. **Landings are written down** on the link: a thread forgets an ended change after a month, and a long goal must not lose its progress.
8. **What agents get**: one tool, `goal`, two fields on `thread_new`, and a line or two in the prompt. A lead is asked for 3 to 7 points and goes on with the work.
9. **API**: `goals` in the state and the `goals` frame, the `goal.*` commands, `goal`, `goalId` and `point` on `thread.create`.

No model is called and no status is written by one (decision 0044).
