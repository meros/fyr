# V0.viewer-zoom-commit: a full-screen page acknowledges zoom only once it has committed a frame at its full-screen size

→ amends V0.viewer-zoom-ack: the page's zoom script waits two animation frames before echoing `state: on` (with its viewport size, and again on `resize`), and the viewer sets `data-zoom="on"` only once that size matches the full-screen frame.

**The flake.** Even with `V0.viewer-zoom-ack`, `V0.viewer-zoom desktop` still failed once in 8,931 checks on a PR that does not touch the viewer: `ctrl+wheel (a trackpad pinch) on the HTML page did not zoom its frame alone, with its layout ({"scale":1,"page":1,"fw":1280,"sw":1280})`.

`V0.viewer-zoom-ack` had the sandboxed page's zoom script echo `{t: "state", on: true}` synchronously inside its `message` handler. That proved the out-of-process frame's main thread had received `state`, not that its compositor had painted and submitted a frame to the browser's hit-test tree at the new full-screen size. On the preview thread (`?mock=1&open=t_w3`), the first HTML preview starts offscreen under `content-visibility: auto` at its inline size (`678 × 299`) with zero paints (`performance.getEntriesByType('paint')` empty). When full screen opens (`1280 × 748`), `postMessage` and its echo travel directly between main threads, while Chromium's visual-property resize, layout, paint and hit-test surface commit run asynchronously. Settling the parent page (`settle()`) waits only on the parent's DOM and frames, so a `ctrl+wheel` dispatched at the stage's centre (`640, 426`) could arrive before the out-of-process frame had committed a full-screen surface.

**How it was confirmed.** Targeted CDP reproductions against headless Chrome confirmed two failure modes after `data-zoom="on"` and parent `settle()`:
- On an out-of-process frame that echoed `state: on` before its first compositor commit (delayed body or a 400 ms main-thread stall scheduled right after `state: on`), Chromium routed `Input.dispatchMouseEvent(mouseWheel)` to the parent document's `<iframe>` element (`5/5` failures on desktop; `3/5` failures on phone pinch).
- On an inline `678 × 299` out-of-process frame resized to `1280 × 800` full screen whose main thread stalled 400 ms after echoing `state: on`, `Input.dispatchMouseEvent(mouseWheel)` at `(640, 400)` — outside the old `299 px` height — was dropped completely (`5/5` failures; neither the parent nor the frame saw the wheel).

With the two-frame echo, every case passed (`5/5` desktop mount, `5/5` phone pinch, `5/5` inline-to-fullscreen resize).

**The fix.**
1. `web/viewbridge/zoom.html` still flips `on` and `zoomed` synchronously on `state` so real gestures work at once, but defers echoing `{t: "state", on: true, w: innerWidth, h: innerHeight}` by two `requestAnimationFrame`s (with a generation counter so newer updates supersede older pending echoes), and re-echoes after two frames on `resize` while `on` is true. `on: false` still echoes immediately.
2. `web/src/viewer-ui.tsx` parses the optional `(w, h)` on `state` echoes, resets `pageOn` when leaving full screen or on a frame reload (`ready`), and sets `data-zoom="on"` only when the reported viewport matches `iframe.clientWidth × clientHeight` within 2 px (`frameSizeMatches` in `web/src/zoom.ts`). Older scripts that omit `(w, h)` remain compatible.
3. `web/test/layout.e2e.mjs` records the frame's `fyrZoom` messages and any parent-level wheel count on desktop failure, matching the phone check's diagnostics.
