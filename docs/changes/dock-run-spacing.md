# V0.dock-run-spacing: the dock's Run card shows its command whole and spaces its rows

→ V0.next-step-dock. *Amends V0.next-step-dock (3).*

The Run card that waits in the dock above the composer clipped its command and set its rows flush against each other, on desktop and phone.

1. **Rows are spaced.** The generic `.ui-card.ask > .ui-card-b.ab { gap: 0 }` in `web/src/ui/components.css` came after the dock's `gap: 8px` with the same specificity and won. The dock rule is now `.ui-card.ask.dockrun > .ui-card-b.ab`, and the why line drops its own bottom margin there, so the why, the command, the root line and the buttons sit 8 px apart.
2. **The command is not clipped.** Its `max-height: 2.5em` (31 px) was shorter than its padding plus one line (36 px). It is now two whole lines plus padding (`calc(2lh + 18px)`) and does not shrink (`flex: none`), nor do the root line and the buttons. The legacy rules in `web/src/layout.css` get the same fix.
3. **Layout test.** `web/test/layout.e2e.mjs` (V0.149, desktop and phone) checks that the dock's command is not clipped and that its rows are at least 6 px apart.
