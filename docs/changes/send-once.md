# V0.send-once: one written message is sent once, also when its text comes back in the field

→ amends V0.quota-auto-continue (5), the client's send guard; the composer of U15, desktop and phone alike. Found by the invariant `thread-duplicate-send` (V0.thread-invariants-recent-bugs).

**Situation.** The owner writes a short message on the phone, taps Send, and taps again a moment later because nothing seemed to happen.

**What happened.** The host took the same text twice, 634 ms apart, as two commands with their own ids, from one phone. The guard of V0.quota-auto-continue works only while the first send is under way, and the first was already taken. A double tap alone does not do this: the send empties the field, and the second tap has nothing to send. The text must have been in the field again. Three ways to get there were found in the code, and each fails a test without this change:

- The phone's keyboard holds the words it composes and can commit them again after the page emptied the field.
- A composer that is replaced while a send is under way (a tab or screen change, a card) kept its own copy of the draft, and the send emptied only the old one.
- White space at the end that the keyboard added or removed during the send made the text look like a new one, and it stayed.

The log does not say which of them it was; a real Chrome gives the same two commands for the first one and not for a plain double tap.

1. **The same text within 3 s is the same message.** After the host took a message, the same text on the same thread within 3 s (`SEND_REPEAT_MS`, the host's own `InvDuplicateSendWindow`) is not sent again; the field empties as after a send, and the message stands in the conversation once. Another message in between, a failed send, a message with files and a press in a live view are never held back.
2. **One draft per thread on the screen too.** Every composer of a thread shows the kept draft, so a send empties the field that is there now, and keeps what the owner wrote in it meanwhile.
3. **White space at the ends is not text** when a send decides what stays in the field; the host trims it as well.

The host still takes what it is sent: it cannot tell a repeat from a message that is meant twice, and the invariant stays as the check.

Tests: `web/test/send-once.test.ts` (both fronts), `web/test/send-guard.test.ts`.
