# V0.ask-settle-clarity: an ask shows what it asks about; a thread whose own work is done settles

→ V0.ask-tool, V0.settle-request. *Amends the ask and settle guidance in the agent prompt and in the `ask` and `settle_request` tool descriptions.* Closes #997.

(1) **An ask says what is already true.** Each question on an ask card states what is already live or tried, so the owner does not answer with a fix that is already in place. For a visual or layout choice the agent shows the alternatives with `show` before the card: a card of text options for a look took several rounds where a card after a mock took one.

(2) **Someone else's part does not hold the thread.** When the thread's own work is done and what is left belongs to another thread or person, the agent names who has it in one line and calls `settle_request`. Its own PR, ask or Run card still waiting keeps the thread open, as before: those conditions are unchanged.

(3) **Tightened, not added.** Each rule is a clause in a sentence that was already there, so the prompt grows by about two lines.
