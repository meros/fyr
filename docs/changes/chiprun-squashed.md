# V0.chiprun-squashed: an opened run chip shows its whole card

→ V0.next-step-chips, Decision 0049.

A press on an optional run chip opens a compact Run card under the chips. The card showed as an empty bar on the desktop (13 px tall) and lost its lower part on the phone: `.ui-card.ask`, the dock's card, came later in `components.css` with the same specificity as `.ui-card.chiprun`, so its `max-height: min(58%, calc(100% - 260px))` and its 24 px side margins won. Under the chips, 100 % is the short row's own height.

1. **The card takes its content's height.** `.ui-card.ask.chiprun` outranks the dock's rule: no maximum height, no shrinking, no side margins. Desktop and phone share the rule.
2. **Layout test.** `web/test/layout.e2e.mjs` measures the opened card on both fronts: its buttons are inside it, its body does not scroll and it lines up with the chips. The earlier check read only its text, which a squashed card still has.
