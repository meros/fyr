# V0.row-text-line-height: a compact row whose second line is text alone is as tall as one with a chip

→ V0.row-placeholder-height, V0.compact-row-title-room. No rule change.

The situation: the owner opens a folded section or scrolls the desktop's list. A row with a PR chip on its second line is 46 px, one with text alone was 44 px, and both hold a 46 px placeholder until the browser first renders them. So a text-only row shrank by 2 px when it was drawn, and the rows below it moved. The layout check of undeclared work (V0.164, desktop) read the plain row in the frame it appeared (46 px) and the flagged row rendered (44 px), and failed when the runner was slow.

1. **The second line is at least 18 px high,** the height of a chip. Every two-line row on the desktop is 46 px, before and after it renders. A row whose heavy work wraps to more lines still grows.
2. **The placeholder check has no 2 px allowance any more,** and it covers rows with heavy work: they may grow, never shrink. It fails every time without point 1.
3. **Checks that read a compact row's box render it first:** V0.164, V0.91 and the paused job's row (S5), as V0.135 did.

The phone's list has no placeholder, and its two-line rows were already at least as tall as the line needs (48 px), so nothing moves there.
