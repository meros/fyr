# V0.header-meters-narrow: the thread header's meters fold on a narrow desktop pane

→ V0.thread-load-header, V0.header-one-block.

The desktop header put the labelled CPU and memory meters (about 230 px) beside the title and Pin, Snooze, Settle and ⋯.
In a half-screen window the title was squeezed to a few letters (29 px at a 1100 px window), and with Retry or a wide
heavy-job chip the buttons left the window.

The header is now a size container (`.thh`, `container: thh/inline-size`). At 760 px or less the meters fold as the
phone's do: two lines, no labels, shorter sparklines. At 560 px or less the sparklines go too. The figures stay, the
press still lists the processes, and the button's aria-label still says the peak. The phone is unchanged: it was
always folded. Nothing here appears by itself or moves the focus; the fold follows the pane's width only.

`V0.header-meters-narrow` in `web/test/layout.e2e.mjs` opens a thread with meters and a heavy-job chip at 1280, 1100,
1000, 900 and 780 px: nothing in the title row leaves the header, the title keeps 160 px or more, and 1280 px keeps
the labels.
