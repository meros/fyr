# V0.unlock-view-press-flake: the layout test presses in the live view once the view has drawn its state and painted

→ V0.unlock-every-screen; a test only. No rule change.

**The flake.** `V0.unlock-every-screen: a press in the live view` failed once in CI, as the only failure of the run, with "timed out after 10000 ms of polls (10 s of wall time) waiting for the view's press to unlock and be sent". The section sends one real mouse press at the button's place in the sandboxed frame. The frame runs in its own process, and `settle()` watches the page's DOM only, so nothing waited for the frame. The press could miss in two ways:

1. **The button moved.** The section measured the button as soon as it existed. The state the page sends to the frame then draws the headline and the steps above the button and moves it down (its top went from 65.5 to 109 px). The click landed on a `span` or the `body`.
2. **The frame had not painted.** Until its first paint, Chrome gives the `mousedown` to the page's own `iframe` element. The frame then gets only the `mouseup`, and no `click`.

**How it was confirmed.** 64 repeats in 8 tabs on a busy host all passed. With only the frame's process slowed (a CDP CPU throttle of 20x on the frame, set before its document loads), 8 of 48 repeats failed with the CI run's message, all by cause 1. With cause 1 fixed, 1 of 96 still failed; a further run at 40x recorded cause 2 (the page's log had `mousedown` on the `iframe`, and the frame had no `first-paint` entry). The CI run kept no such record, so which of the two it met is not known.

**Not the product.** In every repeat where the frame got the whole press and the host kept running, the page already saw the frame focused and its user activation active when the view's message came, and the write unlocked and was sent. The one other failure was a repeat whose processes were suspended for over a minute between the press and its release: Chrome's user activation had ended, so the write was refused as one nobody pressed, which is the safe answer.

**Fix.** The section waits in the frame for its first paint, the headline and the steps, and measures the button in the same evaluation. There is no sleep and no retry. With the frame slowed 40x, 300 of 300 repeats passed, each with the button at its final place.
