# V0.nstep-hover-clip: a next-step chip's top edge is no longer cut off on hover

→ V0.next-step-chips, V0.38. *Amends V0.38.*

In a themed skin a next-step chip lifts by `--ui-hover-y` (1 to 1.5 px) and takes a card shadow on hover. Its row, `.nsteps`, is a child of `.convo-in`, and `.convo-in > *` has `content-visibility: auto` (V0.38), which contains paint: everything above the row's box was clipped, so the chip's top border vanished while hovered.

1. **The row paints freely.** `.convo-in > .nsteps` gets `content-visibility: visible; contain: none` in `web/src/cards.css`, as a full-screen preview's entry does (V0.165). It is one short row at the end of the conversation, so skipping its paint saved nothing. Desktop and phone share the rule.
2. **Layout test.** `web/test/layout.e2e.mjs` checks that the next-step row does not contain paint, on both fronts.
