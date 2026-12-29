# V0.unlock-every-screen: on a read-only device every press that writes leads to the unlock, on every screen

→ SPEC 5.4 (the passkey unlock), decision 0042 6. *Amends V0.passkey-unlock (6): what asks is a card the app draws, not the lock mark's overlay, and whose a write is follows from when it started. Amends V0.passkey-step-up (7) the same way.*

*Amended by V0.cached-lock-ask: a page drawn from its stored copy counts as one the front has not told of its lock.*

**The situation.** The owner presses Merge on a phone or computer that is read-only. The unlock should ask for the passkey and the merge should then go. Some presses only said "This device is read-only", and some left the button busy for ever.

**What was wrong.**

- **The phone asked only where the inbox header was.** The lock mark told the client that the device can unlock, and it also drew the overlay that asks. On the phone the mark is in the inbox header alone. A page opened straight on a thread, a workspace or the Round (a notification, a link) never asked. A page that had shown the inbox first did start the passkey, but when that was cancelled it waited for an overlay that was not there: the button stayed busy, and every later refused write joined the same wait.
- **A slow refusal was nobody's.** The press had to be at most 8 seconds old when the refusal came back, not when the write started. A slow reply passed that, and so did the later merges of a batch.
- **A press inside an agent's view did not count**, because it reaches no listener of the page.

**What changed.**

1. **One card asks, on every screen.** `LockAsk` (`web/src/features/hosts/lock-mark-ui.tsx`) is drawn once by the app, for desktop and phone, over any screen and any open dialog. It also tells the client whether the device can unlock. The lock mark keeps its own overlay for the owner's press on it. Until the front has said what the lock is, the refusal itself is enough, and the passkey is tried.
2. **Every ask ends.** Unlock sends what waits. Not now, leaving the screen, closing the dialog that asked, and two minutes without an answer all refuse it. The button takes a press again, and the reason reads "This device is read-only and was not unlocked. Press again to unlock it."
3. **A write belongs to the press that started it** (`web/src/api/press.ts`). The press is read when the write starts, and all its retries keep it. A batch (Merge all green, Merge all ready, the Round's shared card) gives its press to each of its merges. One no answers for the whole press, so a batch asks once. A press inside a frame counts while the browser says the page was just pressed.
4. **What did not change.** A write nobody pressed opens nothing. The front's checks and the 5 minutes are the same.

**While the owner is typing (U26).** The card takes no focus and no key, and covers the top of the screen, not the composer. The browser's passkey sheet does take the focus, so it opens by itself only within 8 seconds of the press or while the owner has pressed nothing since. After that, a late refusal shows the card alone.

*Tests:* `web/test/lockmark.test.ts` (the ask, its ends, a late refusal, a batch whose 5 minutes end midway). `web/test/layout.e2e.mjs`, sections `V0.unlock-every-screen`: each merge entry on desktop and phone (the thread's card, a row, a change card, the PR tab with its dialog, the board's and the workspace's batch, the Round's single and shared card), once with the passkey cancelled and once with it given, on the mock's `&readonly=locked`. `web/test/auth.e2e.mjs` phase 3: a switch on a settings page opened directly, against a real front with a virtual passkey; on the earlier client it fails on the phone and passes on the desktop.
