# V0.run-card-footer-width: the run card's footer spans the card again

→ V0.ui-cards-migration, V0.one-decision.

V0.one-decision removed the `.runc-dock` footer selector from `web/src/ui/components.css` but left the comma after
`.ui-card.runc > .ui-card-f.runc-b`, so the footer lost its own padding and gap and took the result badge's
`align-self: flex-start`: its tinted bar shrank to the width of its buttons and stopped short of the card's right edge.
The footer has its own rule again (`padding: 8px 12px; gap: 6px`), stretches across the card, and the badge alone
keeps `align-self: flex-start`. Desktop and phone share the rule.
