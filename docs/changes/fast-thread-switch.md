# V0.fast-thread-switch: switching threads on the desktop no longer waits 4 seconds, and on a busy host the press renders before the stream

→ V0.refresh-2026 (5), V0.38 (stream batching), V0.idle-cpu, V0.idle-cpu-away. *Amends V0.38: while the owner is here the stream's updates
are applied at most ten times a second instead of once a frame, and they wait for the owner's press. Amends
V0.refresh-2026 (5): the pane transition takes its new picture once Preact has rendered, not two frames later.*

A press on another thread in the desktop's list took about 4 seconds to show it, and longer on a busy host. Measured
first, with a new harness (below), then fixed at three causes:

(1) **The pane transition waited for frames the browser never draws.** `pane-transition.ts` ran the switch inside a
View Transition whose update waited two `requestAnimationFrame`s before the new picture. Chrome draws no frame while a
transition's update runs, so the frames came only when Chrome gave up on the update, after its 4 s timeout: every switch
from the list held the old picture for 4 seconds. The phone has no pane transition, which is why it was quick. Preact
renders a state change in a microtask, so the update now ends at the next task (`afterRender`); the fade stays as it was.

(2) **A busy stream went before the owner's press.** The stream's updates were applied once a frame, and each flush
re-renders the lists over every thread. On a busy host that filled the main thread, and the frame after a click ran a
flush before it drew the thread the owner asked for. Now (`flush-pace.ts`) a press on the page, or a key outside a text
field (j, k, Enter), holds the stream back 300 ms so the switch renders and paints first, and the flushes come at most
every 100 ms. No update waits longer than 1 s, so the stream never stalls while the owner types or clicks on. Typing in a
field holds nothing back. While the owner is away the flushes stay on the away timer (V0.idle-cpu, V0.idle-cpu-away).

(3) **The Changes badge was counted again on every render.** `needsCount` (the rail's and the phone menu's badge) keeps
its count per threads object, on top of V0.idle-cpu-away's per-thread list: a render that leaves the threads as they
were (a switch, a key) does not walk them again.

Nothing here takes the focus, moves a field or changes what a key does (U26): the stream's updates still arrive, a
fraction of a second later after a press.

**The harness.** `web/scripts/switch-time.mjs` serves `web/dist` in mock mode in headless Chrome, with the window's
focus emulated, and times a switch from the press to the frame that shows the new thread's conversation, at desktop and
phone size. The mock takes `&tall=<n>` (each padded thread gets a timeline of n real-looking events: markdown, tool calls
with long outputs), `&load=<per s>` (live thread updates and agent messages a second, as a busy host's stream) and
`&lag=<ms>` (a slow timeline read). `SWITCH_PROFILE=<n>` prints a CPU profile of one switch, `SWITCH_TRACE=1` the main
thread's work by kind. A measurement, not a test: nothing fails on a number.

RESULTS
