# V0.idle-cpu: an idle window costs almost no CPU

→ V0.38 (4) and (5), V0.state-glyphs (3), V0.app-state-renders. *Amends V0.38 (4) (the state copy was written 2 s after
each change of the hosts; now 2 s after the load, then at most every 5 minutes and when the page is hidden), V0.38 (5)
(while hidden a short timer; now once a second while the owner is away) and V0.state-glyphs (3) (working glyphs looped;
now they move for three rounds when they appear or change).*

On a busy host-a, the window of the desktop app used about 40 % of one core with nobody looking at it: the renderer at
about 45 % and Chromium's GPU process at about 35 % more. It drew frames all the time and rebuilt its lists several
times a second. Four causes, found by profiling an unminified build against a live inbox of 1,440 threads:

(1) **Glyphs that looped for ever.** Since V0.state-glyphs every working row's icon ran an infinite animation on the
parts of an SVG. Chrome does not composite those: it paints them on the main thread every frame, so ten working rows
kept the window painting at 60 frames a second. A glyph now moves for three rounds (`--gl-n`, glyphs.css) when it
appears or its activity changes (the icon is keyed by its glyph), then holds still in its shape, which still says what
the run does. The beam dot's pulse (a change that waits for the owner) does the same.

(2) **Looping motion while the owner is away.** `away.ts` marks `<html data-away>` while the page is hidden or its window
has no focus, and base.css pauses the loops under it: the glyphs, the spinners (`.spin`, `.dbn-spin`, `.ui-spin`) and
the pulse hold their frame and go on from there when the owner comes back. An entrance (a new arrival, a menu) still
plays, so what arrives while the owner is away shows as before. The mark takes no focus and changes no text.

(3) **A 19 MB write every few seconds.** The device's copy of the state (V0.38 (4), IndexedDB `state3`) holds every
thread of every host, 19 MB here, and was written 2 s after each change of the hosts: on a busy host after nearly every
pause in the stream, about every 16 s, at about a second of main-thread time each. It is now written 2 s after the load,
then at most every 5 minutes while the page shows (`cacheSaveDelay`), and at once when the page is hidden or closed. A
change no longer pushes a pending write back. The per-host copies the sync diffs against (V0.state-index) are unchanged.

(4) **Work per stream update.** A busy host sends a few thread updates a second, and each one rebuilds the lists over
every thread. While the owner is away, updates are applied once a second instead of once a frame (`AWAY_FLUSH_MS`), and
at once when the window gets the focus back. In the rebuild itself, the sorts parsed the same ISO times tens of thousands
of times per update (store.ts `ts` keeps them parsed now), and every clock time built a new `Intl` formatter
(format.ts keeps one per kind, made again each hour so a device that moves zones follows).

Both fronts share all of it: the glyph, the CSS, the store and the connection are the same code on the desktop and the
phone.

Measured on host-a with headless Chrome against the live host (6 cores at load 30–60, so the figures are rough), the
renderer and GPU process together over 60 s idle: main 32–42 % of a core; this change 18 % with the window focused
(the motion of new activity and the updates still drawn per frame) and 12 % without the focus, GPU 1 %, before (4)'s
once-a-second updates.

Guard: `web/test/idle-cpu.test.ts`: no CSS animation loops for ever except the three spinners, every loop pauses under
`data-away`, the glyphs move a few rounds, the state copy's schedule, and the away mark following the focus and the
page's visibility.
