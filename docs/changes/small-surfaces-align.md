# V0.small-surfaces-align: small surfaces take their radius and size from the design system

*Amended by V0.ui-marks: the busy load meter in the rail has the small radius and a lift, not a hard frame.*

→ amends `V0.themeable-component-library`, `V0.ui-cards-migration`.

An audit of the small surfaces on both fronts (buttons, chips, pills, badges, counts, fields, toasts, popovers) measured each one's height, radius and type in the mock screens the layout test uses. It found three kinds of drift:

1. **Hard-coded corners.** About 340 `border-radius: Npx` values in the legacy stylesheets (`cards.css`, `chrome.css`, `layout.css`, `phone.css`, `thread.css`, `settings.css` and the rest) never read the `--ui-radius-*` tokens. A skin (`ceramic`, `aurora`, …) or the Radius preset in Settings changed the `ui/` components but left most of the app as it was.
2. **Buttons on one line that did not match.** In the question card's footer, Skip was 30 px with an 8 px corner and "Pick an answer" beside it was 28 px with a 10 px corner. Cancel in the card header used a 6 px corner. Icon buttons (`.ibtn`) and Settle merged (`.sbtn`) used the field radius, not the button radius.
3. **A small tap target on the phone.** The Merge button in an inbox row (`.rneed`) was 24 px tall on the phone, inside a row that opens the thread on a tap.

## What changed

1. **Radii are tokens.** Each single-value radius in the legacy stylesheets now uses the nearest token:
   - 4–6 px: `--ui-radius-xs`
   - 7–9 px: `--ui-radius-s`, and 10 px on a box or a field too
   - 11–14 px: `--ui-radius-m`
   - 15–18 px: `--ui-radius-l`
   - a rule whose selector names a button (`.btn`, `.ibtn`, `.sbtn`, `.m-sbtn`, a toast's `.tb`): `--ui-btn-radius`
   - a fixed-height element whose radius was half its height (a pill or a circle): `--ui-radius-pill`

   Elements that only have a `min-height` keep their scale radius, so a chip or the composer that grows to two lines does not become a stadium. Radii of 1–3 px (bars and marks), the speech-bubble and sheet corners with several values, and the 20+ px radii of fixed round controls are unchanged. With the default warm skin a corner moves by at most 2 px.
2. **One size per button row.** The question card's Skip and Back (`.askb`) and Cancel (`.ahx`) no longer override their size: they take `.ui-btn.sm` (28 px) and `.ui-btn.xs` (24 px) like the buttons beside them. `.ui-btn.ibtn` and `.sec .ui-btn.sbtn` use `--ui-btn-radius`.
3. **Touch size.** On the phone, the inbox row's Merge button is at least 40 px tall (`.m-app .rneed .btn`). The desktop keeps its small button. The phone needs a button of its own size because a tap that misses it opens the thread.
4. **Layout test.** `web/test/layout.e2e.mjs` checks, on desktop and phone, that buttons and chips side by side on one line have the same height and radius in the question card, the inbox and the Changes tab, and that the phone's in-row Merge button is at least 40 px tall.

Nothing here appears by itself or moves the focus. Only sizes and corners change.
