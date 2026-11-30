# V0.keeper-card-fade: the conversation fades out under the Keeper return card instead of being cut at a hard line

→ V0.keeper-return-cards. *Amends V0.keeper-return-cards (the card's separation from the conversation).*

The return card sat above the conversation's scroller with a few pixels of air, so a scrolled message stopped at the scroller's top edge, sliced mid-line in a straight band under the card. It looked like a rendering fault, not a card resting on the conversation.

1. **Tuck and fade.** The card overlaps the top of `.convo` by `--kc-tuck` (18 px desktop, 14 px phone), so content scrolls on under its shadowed bottom edge. `.convo` gets a mask that is transparent under the card and ramps to opaque over `--kc-fade` (30 px desktop, 24 px phone), so text dissolves before it meets the card instead of blending into it. The card's own border and shadow keep the edge distinct.
2. **Nothing hidden at the top.** `.convo-in` gets the tuck plus half the fade as extra top padding when the card is docked, so the first message starts below the card and its fade when scrolled to the top.
3. **Both fronts.** The rule is the same on desktop and phone; only the sizes are smaller on the phone (its card margins are smaller). It is pure CSS: nothing moves focus or changes while the owner types.
4. **Layout test.** `web/test/layout.e2e.mjs` checks that the conversation has the fade mask and that its first message starts at least 4 px below the card at scroll top, on desktop and phone.
