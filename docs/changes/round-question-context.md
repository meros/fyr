# V0.round-question-context: a question card in the Round shows what the thread showed and said for it

→ SPEC 13.6a; V0.round, V0.ask-closes-answer, V0.no-interrupt (U26), `docs/INFORMATION.md` ("Decide a question").

Agents often show screenshots or HTML mockups with `show` and explain the trade-offs in a message right before calling `ask`. In the thread view those stand above the docked card; in the Round the card stood alone, so questions referred to screenshots and details the owner could not see without leaving the Round.

1. **What shows.** When the Round shows a question card (`Decision` with `kind: "ask"`), the client reads the thread's timeline without recording a thread open (`thread.opened` stays for visits to the thread, V0.round-measure). Below the card, "From the thread" shows the previews (`show` images, URL screenshots and HTML pages) since the owner's last message or answered question through the asking run, alongside the asking run's outcome assistant message(s) (V0.ask-closes-answer), in chronological order. Process narration stays folded out. Consecutive image previews sit two-up on desktop and stack full-width on the phone; HTML previews stay full-width on both. Tapping any image opens the full-screen viewer, and file links, thread links and inline images work as in the conversation.
2. **Earlier previews stay folded.** Previews from before the owner's last message or answered question do not clutter the card by default; when any exist, one disclosure ("N earlier previews in this thread") opens them in place.
3. **Not loaded is not empty.** While the timeline is read, a quiet status line below the card says it is loading; if reading fails, it says so instead of looking empty.
4. **Never interrupts (U26).** Everything appears below the question card (and above the phone's sticky Answer bar), so asynchronous loading never shifts the question, options or Other input under the owner's hands or takes focus while they type.
5. **No model call.** Everything comes straight from the thread's recorded events.

Tests: `web/test/round-context.test.ts` (extracting previews and outcome messages, async post-ask previews, scoping at owner messages and answered questions vs mid-run tool approvals, folded earlier previews, handover/retry continuity, deduplication), `web/test/layout.e2e.mjs` (`V0.round` desktop and phone: previews and message visible on `t_ask`, image opens the full-screen viewer, no overflow or focus steal, 44 px targets on the phone).
