# V0.decline-reason: a merge decline carries its reason: Not yet, or Change… with one line

→ SPEC 5.10, V0.101 (2) (Not now / the decline of an ask), V0.136 (the merge ask), the agent's notices (`internal/core/notices.go`). Closes #860.

A decline of a merge ask reached the agent as "was declined by the owner: The user declined it." with no reason. In one day 11 merge declines all meant "not yet" or "not like this", and every PR merged in the end; after almost every one the agent put up a card asking why, which cost the owner another press.

(1) **The card offers Not yet and Change….** On a merge ask, the desktop decision card, the phone's decision card and the change card's need line show Merge, **Not yet** and **Change…**, from one set of words and args (`web/src/decline.ts`) and one field (`web/src/decline-ui.tsx`, `ChangeLine`). Not yet is one press, as Not now was (the desktop's key 2 is Not yet). Change… opens one text line, only from the owner's own press, so it may take the focus; Enter or Send sends it, Escape closes it. The phone sends from its card's bottom bar, as every phone card does, so its line has no Send of its own. Other effects (an update of Fyr) keep Not now.

(2) **thread.answer takes the reason.** With `allow: false`, `reason` is `notyet` or `change`; `change` needs `text` (one line, its whitespace folded). Another reason, or Change with no text, is refused. A decline with no reason (an older client) still works.

(3) **What the agent hears.**
- Not yet: "The owner said not yet for the merge of <PR> at <head>: do not ask again and do not ask why; wait for the owner's message, or for a new head that needs a new ask."
- Change: "The owner wants a change before merging <PR> at <head>: <text>. Make the change, push it, and ask again on the new head; do not ask why." The text is whole, not cut to the first 160 characters as a result's detail is.
- A decline with no reason: "… was declined by the owner: do not ask again and do not ask why; …".

Not now keeps its V0.101 (2) meaning on a change (park until the head changes).

(4) **The agents' instructions.** change_request's description says that a declined merge says why, and never to post a card or ask after a decline to ask why.

While the owner types: nothing here appears by itself. The line opens only from Change…, and a new decision closes it (the card is keyed to the decision).

Tests: `internal/core/declinereason_test.go` (Not yet, Change with its text, refused reasons, the plain decline), `internal/engine/declinereason_test.go` (the tool description), `web/test/decline.test.ts` (words and args on both fronts), and the layout test's V0.decline-reason section (both choices and the line on the desktop card and the phone card, and the command each sends).
