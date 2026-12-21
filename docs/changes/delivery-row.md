# V0.delivery-row: a thread's row and its details say what it delivered and where, not only "settled"

→ V0.delivered (decision 0052), SPEC 7.6. Amends V0.36 (the row's empty PR slot) and V0.settle-request's settle line.

The settled row said only that the thread was done, and a thread whose work landed anywhere but a pull request showed nothing at all; the owner had to open it to learn what it did. V0.delivered keeps what the agent delivered (`settle.delivery`, `settleAsk.delivery`), so the row can say it.

(1) **The slot.** The row's PR slot (`DeliverySlot` in `web/src/row-ui.tsx`, the row of both fronts) is the change or PR chip when the thread has one, otherwise what it delivered, otherwise nothing: the hidden "no pull request" placeholder is gone. A settled thread shows `settle.delivery`; an open one shows `settleAsk.delivery` only when it is auto (Fyr settles it itself). A delivery the owner must still settle is a Your move offer with its own line, so its row shows none.

(2) **The words** (`deliveryLine`, `web/src/delivery.ts`): "Merged PR #12", "Pushed abc1234 to origin/main" (from the host's proof), "Ran: install it (exit 0)" (the Run card's label), "Wrote notes.md", "Handed off to <thread title>", "Sent: example.com/x", "Answered", "Cancelled". The full line with its proof is the chip's title.

(3) **Links**, by the rules of a message's links: a thread id opens that thread (V0.message-links-threads), a file path opens the file once its host says it is there (V0.message-links-files), a URL opens the page, a server on the thread's host through the forward (V0.forwarded-ports). The phone's row gives them as plain text, because the whole row is one tap target there (as "started by" is); the details link them on both fronts.

(4) **Waiting.** An auto delivery that has not settled yet says what it waits for, in the chip's muted text after the delivery and in the details' and composer's settle line: "settles once read" (an answer the owner has not seen), "stays while pinned", "settles once the run ends", else "settles once nothing waits" (`deliveryWait`). It is no Your move cause (core makes no claim for an auto ask) and it never takes the focus: it is text in the row.

(5) **Details.** The thread's details (desktop popover, phone sheet) have a *Delivered* row with the same words and links.

(6) **Tests.** `web/test/delivery-row.test.ts`. The mock client (`?mock=rail&groups=1`) has a settled thread of every kind, an answer that settles once read and a pinned push.
