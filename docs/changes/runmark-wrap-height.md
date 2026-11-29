# V0.runmark-wrap-height: multi-line run status text grows instead of clipping at its one-line height

→ V0.21, V0.quota-wait. *Amends V0.21.*

`.rm` in `web/src/chrome.css` had a fixed `height: 20px`. When a run's end-of-turn message (such as a quota wait or failure reason) wrapped onto two or more lines, the text overflowed the fixed 20 px button on desktop (and the effective 44 px ceiling on phone when wrapping to three or more lines), and `.convo-in > *` (`content-visibility: auto`) paint-clipped the top and bottom lines.

1. **Grow with wrapped lines.** `.rm` uses `min-height: 20px` (instead of fixed `height: 20px`) and `max-width: 100%`, so single-line run marks stay 20 px tall on desktop and ≥ 44 px on phone (`.m-app .rm`), while wrapped messages expand freely on both fronts without clipping. `.rmx` sets `flex: none; white-space: nowrap` so an expanded duration does not break mid-value beside wrapped text.
2. **Layout test.** `web/test/layout.e2e.mjs` checks that the wrapped quota-wait `.runmark` text fits inside both `.rm` and `.cv` without vertical or horizontal clipping on desktop (1280×800 and 1120×800 where it wraps to 2+ lines) and phone (390×844 and 360×640 where it wraps to 3+ lines at ≥ 44 px touch height).
