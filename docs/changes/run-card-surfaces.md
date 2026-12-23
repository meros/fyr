# V0.run-card-surfaces: a Run card that waits is always in Your move, also while its thread works

→ SPEC 6.2a, 7.5. *Amends V0.thread-claims (the order of the claims) and V0.goals-client (what a goal's row counts, by way of its threads).*

The situation: a thread asks the owner to run a command and works on, or leaves a background task running. The card was in the thread's dock, but the row said Working or Waiting and stood in Moving without you, because every kind of work going on came before a Run card. In a goal it was hidden twice: the goal's row stands in for its threads, so it said "3 working" and nothing named the card. A question asked in the same moment did show.

(1) **A Run card stands with the questions.** The claim `run-request` comes right after `ask`, above a live run, background tasks, the queue, a quota wait and a failure. The row, the goal's row ("1 to run: …") and its Open, the round, the counts and the push all read the claims, so they all follow, on desktop and phone.

(2) **A new Run card ends a snooze**, as a new question does. The card keeps when it was asked (`askedAt`); one from before the snooze, or from before this version, leaves the snooze alone.

(3) **What stays.** An optional request is a chip and never in Your move. A question on the same thread still comes first. Once the owner presses Run the thread waits for the command, below the work that goes on.

(4) **Never interrupt (U26).** Only the row's place, the counts and the push change, as for a question asked during a run. Nothing opens or takes the focus.
