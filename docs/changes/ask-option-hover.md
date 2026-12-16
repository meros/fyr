# V0.ask-option-hover: a question's options hover steadily, and a cut option shows its whole text

→ V0.one-decision, V0.hover-cards, V0.polish-visual-skins. *Amends the desktop question card's options.*

*Cause:* in a skin that lifts a control on hover (`--ui-hover-y`, -1.5 px), an option moved up off a mouse resting near its bottom edge. The hover ended, the option dropped back under the mouse and the hover began again, so the option shook. Each round also restarted the browser's `title` tooltip, the only place the whole of a cut label or description could be read, so it seldom appeared, and when it did it came late.

(1) **A steady hover area.** While an option is hovered, an empty strip as tall as the lift fills the gap under it (`.ui-opt:hover::after`, `web/src/ui/components.css`), so the area the mouse rests on does not move.

(2) **The whole text in a hover card.** An option whose label (one line) or description (two lines) is cut shows both whole in a hover card under it (`HoverCard` and `CardView`, `web/src/card-ui.tsx`), after the usual 180 ms rest or on keyboard focus, with "Suggested" on the agent's suggestion. A whole option shows no card. The `title` is gone. The card is a tooltip: it takes no focus and closes when the mouse leaves, so it never changes what the owner's next key does (U26).

(3) **Phone:** unchanged. Its options show the whole description, and a phone has no hover.

Tests: `web/test/layout.e2e.mjs` V0.ask-option-hover: a real mouse on an option's bottom edge in a lifting skin keeps `:hover` across the transition, the long option's card holds its whole text and takes no focus, and a whole option opens none.
