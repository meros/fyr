# V0.goal-progress: a goal's page says how far the work is, what is missing, and what the lead last said

→ amends SPEC 3.19 (what a view of a goal carries, points no fact can close) and 13.6b (the row, the page), decision 0050 (no model's words on a goal); builds on V0.goals-client, V0.goal-closable-points and `docs/INFORMATION.md`.

The goal's page was looked at with real goals, some of them days old with many threads. It answered "is this point done" and little else: a goal most of whose changes had landed read "1 of 11 done", work that had ended without a merge Fyr saw read "Not started", the row said how many threads move and not what they do, and the settled threads pushed all else far down the page.

1. **How far.** The host counts the changes behind a point (`landed` of `work`; a dropped one does not count). The point says "5 of 7 changes landed", and its segment of the bar fills by it.
2. **What is missing.** An open point that has work linked (`begun`) is never "Not started". The host says why it is not done (`missing`): changes that have not landed, a reverted one, a landing only the agent reports, or no merged change linked. Its menu has "It is done": the owner's word makes it their check, ticked, with Undo. When the threads of such a point are all settled, the lead hears of it in the one line of V0.goal-closable-points, with the reason.
3. **What happens now.** The point's line then says what its agent says it does or what it waits for, in place of "Working · Thinking". A point with one thread opens it; with several, a press lists them under the point.
4. **What moves.** The row and the header count by what the threads do and name one: "6 working, 11 waiting: Faster orders" (`waiting` beside `moving`). When something waits for the owner, Open in the header goes there.
5. **The lead's words.** The start of the lead's last message stands under the bar, marked as the lead's, and opens its thread. It is the agent's own message; no model is asked for a text. The lead's prompt says that it shows there. The card of an owner's check has the same from the agent that did the work.
6. **Finished things fold.** More than two done points are one line while others are left, and more than two settled threads are one line; a press opens them. "Since you last looked" says a piece of work once: a thread that merged is not also listed as started and settled. Without you is left out while it is empty.
7. **A finished goal** says how many points were done, and for the others what was left. The composer says that a settled lead comes back with a message.
8. **Fyr's own tools have words** where an agent's activity shows: "Reading another thread", not "Fyr thread read".

**While the owner types or reads (U26).** Nothing here takes the focus. What folds is chosen as the page opens: a point that gets done or a thread that settles later keeps its place. The lead's box keeps its height while the lead runs.

Situation in `docs/INFORMATION.md`: "How far is the goal?".

Tests: `TestPointProgress`, `TestGoalUnprovenPoints`, `TestViewGoal`, `TestActivityLabels`; `web/test/goals.test.ts` and `information.test.ts`; the layout section V0.goal-progress over `?mock=rail&goals=big`, a made-up goal of eleven points and 24 threads.
