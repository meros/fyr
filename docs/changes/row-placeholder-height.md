# V0.row-placeholder-height: an inbox row that is not rendered yet holds the height it will have

→ V0.ui-responsiveness, V0.compact-row-title-room. No rule change.

The situation: the owner opens a folded section or scrolls the desktop's list. Compact rows use `content-visibility: auto`, so the browser holds a placeholder height for a row until it renders it. The placeholders were 46 px and 32 px, the heights of the whole row, but `contain-intrinsic-size` is the size of the content box, and the row's 4 + 4 px of padding come on top. Each row stood 8 px too tall until its first render, then shrank, and the rows below it moved. A layout check that measured a section in the frame it opened (V0.135, desktop) saw 54 px and 40 px and failed; on a slow runner that frame is easy to hit.

1. **The placeholder leaves the padding out:** 38 px and 24 px, so a row holds 46 px and 32 px before and after it renders. A row whose second line is text alone is 44 px, so it still shrinks by 2 px; a row whose heavy work wraps to more lines grows, as before.
2. **The layout test compares the two heights** of each compact row, on a copy measured before its first frame, so it fails every time and not only under load. The V0.135 check measures the rows as rendered.

The phone's list does not use `content-visibility`, so it had no placeholder and does not change.

*Amended by V0.row-text-line-height: a row whose second line is text alone is 46 px too, so it no longer shrinks.*
