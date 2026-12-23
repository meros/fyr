# V0.messages-never-fold: the agent's messages never fold; an earlier message of a run stays quiet but in sight

*Amended by V0.runs-fold: the messages of a run fold once it has ended, and the agent is told so.*

→ V0.41 and decision 0011 (rule 1, Consequences), V0.midrun-answer (3).

(1) **The cause.** V0.41 makes only the agent's last message of a run an outcome, and every earlier one a step that folds with the tools once the run moves on. Position cannot tell narration ("Test first:") from a finding ("The hand-off is sound: the fallback keeps the server cards up"), so findings written mid-run disappeared behind a line like "2 messages · Ran 5 commands". Text the agent writes is written to the owner; it should not take a tap to find.

(2) **Messages never fold.** In `pace()` (`web/src/conversation.ts`) an agent message that is a step (not the outcome) is not put into a fold: it ends the stretch of steps before it and starts a new one after it. Only tool calls, effects and other machine lines between two messages fold. A quiet text (the one-line text of a live-view turn, V0.37) still folds as before.

(3) **The weight stays.** An earlier message still has the process role: muted ink and the smaller size of decision 0011. The last message of the run, the one before a question (V0.ask-closes-answer) and the one before a mid-run message the agent read (V0.midrun-answer) stay outcomes at full weight. Nothing is classified by its wording.

(4) **Desktop and phone** render the same entries from `pace()`, so both change together.
