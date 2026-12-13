# V0.idle-cpu-away: a window the owner is not in rebuilds, measures and polls less

→ V0.idle-cpu (4), V0.80 (5), V0.list-motion, V0.thread-load-header. *Amends V0.idle-cpu (4) (stream updates applied
once a second while the owner is away; now every 5 s) and V0.80 (5) (the client reads the load every 5 s while the page
is visible; now every 30 s while the owner is away, at once when the focus comes back).*

The desktop app's window is open all day and mostly without the focus: on a tiling desktop another window has it, and
the page still counts as visible. A host's stall recorder had the window's Chromium as the top process in a good share
of the desktop's CPU stalls, most of them while agents built and so sent updates all the time. Profiling the client
against a live host (three hosts, about 1,400 threads, Chromium in a headless Wayland compositor with the GPU, the
window without the focus) found the main thread busy about 4 % of a core with the page untouched, on three things:

(1) **A list rebuild every second.** Each flush of the stream's updates rebuilds the lists over every thread
(`useAppState`, the rail's counts), and a busy host has an update in nearly every second. While the owner is away the
updates now wait 5 s (`AWAY_FLUSH_MS`), and the focus coming back draws what waited at once, as before.

(2) **The list's motion.** Each change of the list measured every row before and after it and played a move on each
(V0.list-motion): a forced layout and frames per update. While the owner is away the list keeps its anchor row and lands
in its new order with no motion; nothing past the anchor row is measured.

(3) **Polls.** The machine load was read from every host every 5 s while the page was visible, so a front with three
hosts made three reads every 5 s all day, each re-rendering the rows that show a CPU figure. While the owner is away it
reads every 30 s (`AWAY_POLL_MS`), and the focus coming back reads it at once. A thread's load history (15 s) is not
read while away.

And one per update: the rail's "need you" count sorted every change of every thread on each render. It is kept per
thread object now (a stream update replaces only the threads it changed), and the phone's Changes item reads it once.

Nothing here appears by itself or takes the focus: it changes how often the page redraws while the owner is elsewhere.
The focused window is unchanged. Both fronts share it all: the store, the list and the polls are the same code.

Measured on host-a over 180 s, main and this change side by side in one compositor, both without the focus and on the
same live stream (456 updates): the page's renderer and the rest of its Chromium 7.1 % → 5.0 % of a core, the main
thread's tasks 3.9 % → 1.9 %, style recalculations 1.65 → 0.58 a second, load reads 108 → 18.

Guard: `web/test/idle-cpu.test.ts` (the away flush and poll intervals, the load poll's away check and focus read, the
list's still path), `web/test/board.test.ts` (the need count follows a replaced thread).
