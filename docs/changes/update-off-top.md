# V0.update-off-top: the update's line sits at the top of the window only for a failure or Restart now; a running update is a quiet mark

→ V0.39, V0.118, V0.83, V0.train-home. *Amends V0.118 (1) and (2) (where the status sits) and the #85 check (the dismissed result it tests is a failure now).*

*Amended by V0.update-waits-for-work: an update that waits for Fyr's own work is the quiet mark too, with Restart now under it.*

The top of the window had grown to four lines that could all show at once (freeze, a host's stall, the update, the merge train), and most said something that needed nothing from the owner. The rule for the top of the window is now: **a line there only when it needs the owner's press or something is broken.** The freeze line (Thaw) and the stall line fit and stay; V0.train-home moved the merge train to the Changes board. This entry applies the rule to the update status.

(1) **On top.** The update's line (`DeployBanner`, `web/src/deploy-ui.tsx`) shows only for a failure (red, Details, ×, dismissed until the next result, #85) and while the update waits for running threads with **Restart now** (V0.83: phase `drain`, a blocking thread, the host live). It keeps V0.118's place and rules: in the layout, never over a control, one line that a press opens. `deployOnTop` (`web/src/deploy.ts`) says which.

(2) **The quiet mark.** Everything else the line showed is a small button instead (`DeployMark`): a spinner while Fyr downloads, builds, checks, tests, drains with nothing to restart for, switches or is away ("Restarting Fyr · back in a few seconds"), and a green dot for a success ("Fyr is updated"), which still shows 5 s from when the page first sees it, only within 60 s of its end, and is stored as gone (#85). The mark's title and accessible name are the sentence, so the desktop's tooltip shows it on hover; a press shows it in a card beside the rail (a press outside or Escape closes it). A client-only update (V0.81) shows neither.

(3) **Where.** On the desktop the mark sits in the rail just above the connection foot (`.rupd`), a place that does not move anything else. The phone has no rail, so the mark sits in the inbox header beside the connection, as the rail's connection foot is there, 44 px for touch; a tap opens a bottom sheet with the sentence (no hover on a phone). The phone's header is not shown while a thread is open; a running update needs nothing from the owner, and Restart now and a failure stay lines on top on every screen.

(4) **No interruption (U26).** The mark appears, changes and goes by itself without taking the focus, without moving a control the owner uses and without opening anything; the card or the sheet opens only from the owner's press.

Tests: `web/test/deploy.test.ts` (which phases are on top); `web/test/layout.e2e.mjs` V0.118 per phase at 1280 × 800, 390 × 844 and 360 × 640: `drain` and `failed` keep the line's checks (in the layout, over no control, inside the safe area, Restart now, Details and Dismiss); `build`, `test`, `switch` and `done` show no line but the mark, in the rail or the inbox header, inside the screen, over no control, 44 px on the phone, named by the sentence, which a press shows; a success's mark goes by itself; `client` shows neither. #85 dismisses a failure and reloads. The phone screens gain "update mark (V0.update-off-top)".
