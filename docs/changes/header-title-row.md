# V0.header-title-row: a long title in a narrow thread header gets its own line

→ V0.header-meters-narrow, V0.quiet-header.

In a half-screen desktop window the thread header's folded meters and Pin, Snooze, Settle and ⋯ still took all but
about 200 px of the title row, so most titles were cut to a word or two.

When the header (`.thh`, a size container) is 760 px or less inside its padding, the title row may wrap: a title that
does not fit on one line beside the meters and buttons takes the first line to itself (still two lines at most), and
the meters, the heavy-job chip and the buttons move to a line under it, the buttons at its right end. A short title
keeps the one line. A wider header is unchanged. The phone's header has icon buttons only and keeps its own layout.
Nothing here appears by itself or moves the focus; the layout follows the pane's width and the title only.

`V0.header-meters-narrow` in `web/test/layout.e2e.mjs` now also checks that the short title of t_w2 stays beside the
buttons, and opens t_w3 (a long title) at 1280, 900 and 780 px: in a header of 760 px or less the title has the whole
width and the buttons are under it, in a wider one they share the line.
