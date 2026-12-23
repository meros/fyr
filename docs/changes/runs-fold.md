# V0.runs-fold: a run that ended is one line and its last message; everything in it opens with a press

*Amended by V0.remove-catch-up: "Where you left off" (3) is gone; a fold opens only by a press on its line.*

→ V0.41, V0.messages-never-fold, V0.midrun-answer, decision 0011, [`INFORMATION.md`](../INFORMATION.md) (principles 9 and 10). SPEC 13.5.

Why: V0.messages-never-fold kept every message of a run in sight, because findings had disappeared behind a fold. Most runs are now started by another thread or by a notice of Fyr, and most of what an agent writes during a run tells how the work goes, so the conversation became a long scroll past it. The owner chose that every run folds, on two conditions: the agent knows it, and all of it can be opened.

(1) **What folds.** When a run has ended, its earlier messages fold with its tool calls into one line, "Worked 6 min · 4 messages · ran 12 commands", over the last message in full. That line is also the run's end, so no second line says it. A message from another thread that arrived during the run folds with it ("1 from another thread"). The last message before a question and an answer to a message of the owner's sent during the run stay outcomes at full weight (V0.ask-closes-answer, V0.midrun-answer), and so do previews, failures and cards that wait.

(2) **A live run** shows its newest message, and folds the ones before it. While the owner is scrolled away from the end, a message they may be reading does not fold; it folds once they are back at the end.

(3) **Nothing is hidden.** One press on the line opens every message, call and result of the run, in order; "Where you left off" opens the fold that holds the first new message and lands on it. No text is dropped or shortened by the fold.

(4) **The agent knows.** The prompt says what folds and what follows from it: the last message stands on its own, with every finding, warning, decision and link that matters, also one written earlier in the run, then what is delivered, what is left and whose move it is (`promptReport`).

(5) **"Worked", not "Finished".** The line is about the turn; whether the thread is done is said by its state.
