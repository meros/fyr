# V0.workspace-section: the open workspaces have their own section in the inbox, and each unfolds to its threads

→ amends SPEC 6.4 (the sections as built), 13.1 (U1) and 13.6b, V0.goals-client, V0.workspace-ux, V0.one-needs-count, V0.queue-in-moving and V0.hold-and-stopped.

*Amended by V0.lead-row: the lead is the first row of its group, with a mark and the name "Lead".*

**Situation (`docs/INFORMATION.md`): Triage the inbox.** A workspace's row stood in for all its threads and moved between Your move, Moving and Finished. So a question from one of its threads was a count on a row ("1 choice, 2 to merge") and took one more press to read, and a workspace was never in the same place twice. A switch, Grouped or All threads, was the way around it: the owner had to choose between the threads and the workspaces.

Now what waits is always a row, and each workspace has one fixed place. The same on the desktop and the phone.

1. **Order.** Pinned, Your move, **Workspaces**, then Stopped, Finished, Moving, Snoozed and Settled as before. Without an open workspace there is no section, no rail button and no line in the phone's section menu.
2. **A thread that needs the owner is a row of Your move**, in its usual group (Answer, Approve, Unblock, Settle) with its usual action. It names its workspace, cut at half of the line so that what waits is still read. The name stands where the project's name or "from ‹thread›" stood: it says more of where the thread belongs.
3. **Each open workspace has a fixed row**, oldest first. News never reorders them. The row says what waits before what moves: "1 in Your move · 1 stopped · 4 moving", and while it is folded also what moves.
4. **The arrow unfolds, the name opens the workspace.** The arrow is a button (Tab, Enter, Space; 44 px on the phone). On the desktop → and ← unfold and fold the marked workspace, and `g w` goes to the section; `g 1` to `g 6` keep their sections.
5. **A group is folded until the owner unfolds it**, and the device keeps it. It holds the threads that move, are on hold or stopped, in the order they joined. Finished, snoozed and settled ones are one line at the bottom ("3 finished · 17 settled"), which unfolds too.
6. **The switch Grouped / All threads is gone.** Each thread is drawn once, so there is nothing to choose.

**Each thread is drawn once.** What that means in the cases beside the plain one:

- **What a workspace itself asks** (Close, a check) is a row of Your move under its group, beside the fixed row. Both are the workspace, so `j`/`k` stop at it once, at the ask, and `g w` marks the first workspace that asks nothing. A workspace that can be closed covers its threads' offers to settle, as its card in the round does: they count once.
- **The number of Your move** is still the cards a round started now would hold (`yourMoves`), and now always equals the rows that wait. In All threads a workspace's own ask was not shown; it is always shown now.
- **A pinned thread** stays in Pinned with its workspace's name. The group says so: "1 pinned at the top", or "1 pinned waits for you".
- **Threads the filters or the quiet hours hide** are counted in the group ("2 hidden by the filters · 1 in quiet hours"), so the group's rows and its workspace's page never disagree without a word. A snoozed thread is in the bottom line.
- **Search.** A thread found by its own words is a row in its own section, with its workspace's name. A workspace found by its title or a point shows as its row, with its other threads under the arrow.
- **On hold.** A group with threads on hold says "2 on hold" with Resume all. The headings in Moving cover threads of no workspace.
- **The queue for heavy jobs.** Reorder queue stays on Moving's header and holds the queued threads of the workspaces too, also when Moving has no row of its own.
- **The open thread behind a fold** is drawn alone where the marked row is always drawn, tagged "In folded workspace" (V0.192). Nothing unfolds. `j`/`k` go on from its place.
- **Settle all, Select all and Shift+E.** The buttons act on the rows of their own section, never on a group. Shift+E on a row of a group takes that group.
- **A workspace without threads** is a row without an arrow and says "No threads yet".

**U26, while the owner types.** Nothing that arrives folds, unfolds or reorders a workspace, moves the focus or opens anything. A thread that starts or stops waiting moves between Your move and its group as threads move between sections today, held still under the pointer in the same way.

**Tests.** `web/test/workspace-section.test.ts` (each thread once, the words, folds, filters, holds, search, the walk) and the layout test's section V0.workspace-section: the desktop, 390 px and 320 px, folded and unfolded, a very long name, a large workspace, the keys, a reload, and news while the search field has the focus.
