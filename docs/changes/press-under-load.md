# V0.press-under-load: a layout check that fails with a finger down no longer fails the next one, and V0.189 waits for the rows it settled

→ a test only (`web/test/layout.e2e.mjs`). No rule change.

**The flake.** One CI run on a slow runner (calibrated at 3.8x) failed two phone checks: `V0.189 phone` never got the sheet of a long press, and `V0.33 phone delivery` never got the message its tap on Cancel should have cancelled.

**The causes.** The two sections were repeated with the page's CPU slowed 6x on a busy host, with a log of where each touch arrived.

1. **V0.189 pressed where the row had been.** After Select all and Settle it waited for the toast and then measured the next row. The toast comes with the host's reply, but the settled rows leave after it, when the stream brings their updates (as in V0.bulk-settle-seen-flake). The list then got shorter, its scroll went back to the top and the row moved 42 px, between the measurement and the touch. The touch landed on the header of Finished.
2. **V0.33 paid for V0.189.** `tapCenter` lifted the finger only when the press had worked. A long press that failed left the finger down in its tab, and Chrome gave the page nothing of the next touch there, in whichever section came next. A section that leaves a finger down, followed by V0.33 in the same tab, failed 3 of 3 times with the CI run's message, on an idle page too. The CI run does not say which tab ran what, so that it was the same tab there is inferred, not seen.
3. **A third one, found on the way: `V0.189 desktop`, Finished's Settle all.** The open thread settles too, so the app opens the next one, which is unread, and soon marks it seen. The check waited for Finished to hold no seen row; on a slow page that thread was seen before the check looked, and the wait could not end.

**Not the product.** No press was lost or cancelled by a redraw. With the finger down on a row or on Cancel while its thread was updated every 20 to 25 ms, 11 of 11 presses did their work. Taps sent before the page's first paint (41) all arrived as well.

**The fix.** There is no sleep and no retry.

1. `tapCenter` lifts the finger whether or not the state came, and a tab that takes its next section first ends any touch left in it.
2. V0.189 waits for the rows it settled to leave the list before the next press. On the desktop it follows the settled and the unread threads by id.
3. A press whose state never comes now says what the touch landed on, or that the page got none.
