# V0.fast-thread-switch: switching threads on the desktop no longer waits 4 seconds, and on a busy host the press renders before the stream

→ V0.refresh-2026 (5), V0.38 (stream batching), V0.idle-cpu, V0.idle-cpu-away. *Amends V0.38: the stream's updates still go once a frame, but
the frame that paints a thread that opens leaves them to the next. Amends
V0.refresh-2026 (5): the pane transition takes its new picture once Preact has rendered, not two frames later.*

A press on another thread in the desktop's list took about 4 seconds to show it, and longer on a busy host. Measured
first, with a new harness (below), then fixed at three causes:

(1) **The pane transition waited for frames the browser never draws.** `pane-transition.ts` ran the switch inside a
View Transition whose update waited two `requestAnimationFrame`s before the new picture. Chrome draws no frame while a
transition's update runs, so the frames came only when Chrome gave up on the update, after its 4 s timeout: every switch
from the list held the old picture for 4 seconds. The phone has no pane transition, which is why it was quick. Preact
renders a state change in a microtask, so the update now ends at the next task (`afterRender`); the fade stays as it was.

(2) **A busy stream went before the thread the owner opened.** The stream's updates are applied once a frame, and each
flush re-renders the lists over every thread. On a busy host that filled the main thread, and the frame after a press on
a row ran a flush before it drew the thread the owner asked for. Now (`flush-pace.ts`) the render in which the open thread
changes, on the desktop and the phone, marks the opening until its frame has run, and a flush waiting in that frame
goes to the next one. The stream is one frame later, only then; a press elsewhere, a key or typing changes nothing, and while the owner
is away the flushes stay on the away timer (V0.idle-cpu, V0.idle-cpu-away).

(3) **The Changes badge was counted again on every render.** `needsCount` (the rail's and the phone menu's badge) keeps
its count per threads object, on top of V0.idle-cpu-away's per-thread list: a render that leaves the threads as they
were (a switch, a key) does not walk them again.

Nothing here takes the focus, moves a field or changes what a key does (U26): the stream's updates still arrive, one
frame later right after a thread opens.

**The harness.** `web/scripts/switch-time.mjs` serves `web/dist` in mock mode in headless Chrome, with the window's
focus emulated, and times a switch from the press to the frame that shows the new thread's conversation, at desktop and
phone size. The mock takes `&tall=<n>` (each padded thread gets a timeline of n real-looking events: markdown, tool calls
with long outputs), `&load=<per s>` (live thread updates and agent messages a second, as a busy host's stream) and
`&lag=<ms>` (a slow timeline read). `SWITCH_PROFILE=<n>` prints a CPU profile of one switch, `SWITCH_TRACE=1` the main
thread's work by kind. A measurement, not a test: nothing fails on a number.

(The mock's stream no longer builds every thread to stamp each live event with its host, which made the mock, not the
client, the busy one under `&load`.)

Measured on a shared machine whose load moved between runs, so the times move too. Medians in ms from the press to the
painted conversation, desktop 1280×800, the same build with and without these changes; each row's before and after ran
back to back:

| load | open | before | after |
|---|---|---|---|
| none, CPU as is | first / revisit | 4060 / 4106 | 173 / 277 |
| 200 threads × 400 events, 20 updates/s, CPU 4× slower | first / revisit | 5317 / 5327 | 881 / 764 |

The phone had no 4 s wait and does not change beyond the noise. What a loaded desktop switch still spends is mostly the
browser's style and layout of the new pane and its 400 events; drawing a long timeline in parts is a follow-up.
