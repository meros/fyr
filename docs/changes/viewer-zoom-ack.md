# V0.viewer-zoom-ack: a full-screen page tells the viewer it zooms, and the layout check waits for that

→ amends V0.viewer-zoom: the page's zoom script echoes the viewer's state, and the frame's `data-zoom` says `on` once the page has it.

**The flake.** On a PR that does not touch the viewer, `V0.viewer-zoom desktop` failed once out of 8,902 checks in the full 8-tab layout run: `ctrl+wheel (a trackpad pinch) on the HTML page did not zoom its frame alone, with its layout ({"scale":1,"page":1,"fw":1280,"sw":1280})`. The check opens the HTML preview full screen, waits for the frame's `data-zoom="ready"`, settles, and sends one ctrl+wheel. `ready` only said the page's zoom script had run, which happens when the page loads, before full screen. The script acts on a wheel only once the viewer has told it that it zooms (the `state` message the viewer posts when full screen opens). Nothing waited for the page to have that message.

The sandboxed page runs in its own renderer process (an out-of-process frame: Chrome lists it as its own `iframe` target). Settling the app's page says nothing about that process. When the frame's main thread was busy as full screen opened, as it can be in an 8-tab run, the page handled the wheel before the queued `state` message, or never got it, so it treated the wheel as its own. The single wheel was lost and never sent again.

**How it was confirmed.** A throwaway copy of the check attached to the frame's target and kept its main thread busy for 1.5 s (`Runtime.evaluate` of a busy loop) as full screen opened, then sent the wheel after the old waits. It failed 4 of 4 runs with the CI's text. The frame posted no `wheel` message even 1.5 s after the busy loop ended. With no busy loop it passed. Throttling the app page's CPU (`Emulation.setCPUThrottlingRate`) did not reproduce it, because that throttles only the app's process and not the frame's.

1. The page's zoom script answers every `state` message with `{t: "state", on}`. The viewer keeps the page's last answer, and the frame's `data-zoom` is `on` while full screen is on and the page has said so (`ready` as before otherwise). It is only a sign for tests and the inspector: no code waits on it, and a page served with an older script still zooms as before.
2. The check waits for `data-zoom="on"` in place of `ready`, for the desktop's ctrl+wheel and the phone's pinch alike. With the same 1.5 s busy loop, the wheel then zoomed the frame on every run, after the page's `state true` answer.

A real user who pinches within a moment of opening full screen, while the page is busy, can still have that first gesture go to the page. It is the page's own, as in any other frame, and the next one zooms.
