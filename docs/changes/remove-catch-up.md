# V0.remove-catch-up: a thread that changed since you last looked opens at its end, with no "Since you looked" block over it

→ SPEC 13.5 (the Conversation tab). *Amends V0.catch-up (the block is removed), V0.owner-words (8) (what the block says), V0.runs-fold (3) (the jump that opened a fold), V0.ux-inbox-vocabulary-queue (4) (the block no longer is one of the places that say "Your move").*

**Why.** The block covered the top of the conversation on every return to a thread and had to be closed or scrolled away. What it said is already on the screen: what the thread asks is in the dock and the inbox row, the last step is the end of the conversation, where the thread opens, and the changes have their own tab.

(1) **Removed on both fronts.** `CatchUpBlock`, its logic (`catch-up.ts`), its styles, its mock (`&since=1`) and its tests are gone, with "Where you left off". So is the code that opened a fold for that jump; a run still folds, and a press on its line opens it. The seen mark (SPEC 6.4) stays: the inbox uses it.

(2) **Kept.** The end arrow with its count of new messages, the jumps (V0.conversation-jumps), and the scroll fix of V0.catch-up-scroll-race. "New since you looked" in the Changes tab (V0.65) and "Since you last looked" on the goal page do not change.
