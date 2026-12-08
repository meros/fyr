# V0.space-scale: padding, margin and gap come from one space ramp, control heights from one ladder, and a test keeps them there

→ V0.type-scale. Amends SPEC U9 ("a 4 px grid") and the Space and shape rules of `design/system/README.md`. Amends V0.agent-pill (4): the desktop field is 32 px, not 34.

**Why.** After the type scale, space was the other half of the hierarchy. The stylesheets held about 1,700 padding, margin and gap declarations and 580 heights. Most were on a 4 px grid with 2 px half-steps, but about 160 were odd (3, 5, 7, 9, 11, 13, 15 px) or between steps (18, 22). Control heights were spread over 22, 26, 30, 34, 38, 46, 54 and 58 px, so buttons, fields and tabs beside each other did not line up. The systems compared (Primer, Carbon, Atlassian, Radix, Tailwind, Material, Apple HIG, Vercel) agree on a few rules:
- a 4 px unit, with 2 px half-steps in dense UI;
- a ramp of about ten steps, with most of the work done by 4, 8, 12, 16 and 24;
- grouping by proximity, with each level at least 1.5× the one inside it;
- control heights on a ladder (24, 28, 32, 40), with vertical padding derived from the line height;
- touch targets of 44 px or more.

1. **The ramp** (`design/system/tokens.json`, `space-N` = N px): 2, 4, 6, 8, 10, 12, 14, 16, 20, 24, 32 and 48. The tokens were `space-1` … `space-8` in units of 4; they are now named by their pixels, like `--fs-N`.
2. **The control ladder** (`control-N`): 20, 24, 28, 32, 36 and 40 on desktop; 44, 48, 52, 56 and 60 on touch.
3. **Migration.**
   - An odd space goes to the multiple of 4 one pixel away: 3 and 5 → 4, 7 and 9 → 8, 11 and 13 → 12, 15 → 16. Then 18 → 20 and 22 → 24.
   - Heights: 22 → 24, 26 → 28, 30 → 32, 34 → 32, 38 → 40, 46 → 44, 54 and 58 → 56.
   - In the same rule, a square's width and a line height that equalled the old height follow it. A meter's 1.5 px gap is 2.
   - Values over 24 px are alignments to an icon column or a box, and stay as they are.
4. **Rules** in `design/system/README.md`, Space and shape: grouping by proximity, inset, stack and inline, control padding = (height − line height) / 2, touch targets, separation by space before lines, and nested radius = outer − gap.
5. **Guard.** `web/test/space-scale.test.ts` fails on a padding, margin or gap of 24 px or less that is off the ramp, and on a height or min-height from 20 to 60 px that is off the ladder.

Desktop and phone change together. Nothing here appears by itself (U26).
