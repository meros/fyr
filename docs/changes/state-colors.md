# V0.state-colors: each state hue is used through the same emphasis tiers, beam means needs you only, and every custom property a stylesheet reads exists

→ V0.type-scale, V0.space-scale. Amends SPEC U9 (the palette) and the Colour rules of `design/system/README.md`, which gain a State colour section; corrects that file's icon list to the shapes `web/src/icons.tsx` draws.

**Why.** The comparison of Primer, Atlassian, Carbon, Radix, Material 3, Apple HIG, Geist and WCAG 2.2 found that Fyr's state model already follows the shared rules:
- a few status hues, one of them reserved for "needs attention";
- shape and colour together, never colour alone;
- in-progress states kept neutral, so the screen does not become a rainbow.

What drifted was the layer below that model. The systems give each hue a fixed set of emphasis tiers (text, subtle wash, muted border, solid). Fyr's stylesheets instead mixed the four hues by hand in about 45 places: washes from 4 to 16 %, borders from 22 to 55 %, over three different surfaces.

The same audit found five properties that were used but never defined:
- `--hover`: three hover backgrounds on the project page drew nothing.
- `--ok, #16a34a` and `--warn, #d97706`: two setup pills always fell back to off-palette green and orange.
- `--surface-2` and `--nmw`: the fallback was always used.

The selected inbox row was also tinted with beam in the dark theme and ringed with it in the light one, so a selected row looked like it needed the owner.

1. **Tiers.** `web/src/base.css` defines, for each hue:
   - `--<hue>-wash` (about 10 %, alpha), added for signal and calm; beam-wash and harbour-wash already exist;
   - `--<hue>-tint` (about 20 %, alpha);
   - `--<hue>-border` (35–40 % into `line`).

   All of them are mixed from the theme's hue, so the dark theme and the skins follow. Every hand mix of a state hue becomes the nearest tier: up to 12 % → wash, up to 26 % → tint, more → border.
2. **Beam means needs you.** The selected row takes `select` with a `harbour-tint` edge, never beam. The README lists the one other use: `beam-mark` for a meter's warm level.
3. **Undefined properties.**
   - `--hover` → `sunken`.
   - The setup pills: ok → `calm`; an optional step not yet done → `ink-muted`, since not-started is neutral.
   - `--surface-2` → `surface`; `--nmw` → its fallback width.
4. **Rules.** `design/system/README.md`, State colour, has:
   - the table of meaning → hue → shape → states;
   - one hue, one meaning;
   - never colour alone;
   - the tiers and when to use each;
   - interaction as an overlay on the state;
   - every property exists.
5. **Guard.** `web/test/state-colors.test.ts` fails when:
   - a stylesheet mixes a state hue outside `base.css` and the skins;
   - a stylesheet reads a custom property that no stylesheet or client code sets;
   - the nine row states change colour (four hues, the rest neutral).

Desktop and phone change together. Nothing here appears by itself (U26).
