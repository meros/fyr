# V0.stl-preview: an STL file previews as a 3D model you can turn

→ amends V0.message-links-files (a new file kind), V0.attachment-doc-preview (a new frame in the viewer), V0.165 (the viewer).

**Why.** Agents that do CAD work write STL files, and an owner who attaches one wants to see it. An STL path in a message opened the "not text" note, or showed an ASCII STL as numbers. A sent STL was a file chip that only downloaded.

(1) **The host.** `hostfs.ThreadFile` gives `.stl` (any case) the kind `model` and serves it as `model/stl`. It checks the extension before it sniffs the content, because an ASCII STL is valid text. The route and its headers stay the same (`sandbox`, `nosniff`, `no-store`).

(2) **The viewer.** An STL opens in the image viewer of V0.165 as the frame `stl`, with the same bar, Download, Close and Back. A press on a model path in a message opens it, and so does a press on a sent attachment named `*.stl` or typed `model/stl`, `application/sla` or `application/vnd.ms-pki.stl`. The client draws it with WebGL (`web/src/stl-view.tsx`) and needs no library: one shaded mesh is about 200 lines, and three.js would add some 600 kB to a bundle the phone loads. The parser (`web/src/stl.ts`) reads binary STL when the size matches the triangle count in the header (a binary header often starts with `solid` too) and reads ASCII otherwise. It computes face normals itself, because the stored ones are often zero. The model is centred and fitted to the screen whatever its shape. Z is up, as in CAD.

(3) **Gestures.** The same on both fronts: drag (one finger or the mouse) turns the model, pinch or the wheel zooms, and a double press puts it back. The canvas takes every touch (`touch-action: none`), so the page neither scrolls nor zooms under it. Swiping to the next item does not work on a model, because the swipe turns it. The ‹ › buttons still move between items, as they do for a PDF.

(4) **Limits.** A model over 64 MB, a file with no triangles, and a browser without WebGL each get a note with Download instead.

(5) **Never interrupt.** Nothing opens by itself: the viewer opens only from the owner's own press.

(6) **Tests.** `TestThreadFile`: an ASCII `part.STL` has the kind `model`. `web/test/stl.test.ts` covers binary (with a `solid` header), ASCII with a cut-off last triangle, empty files, and how an STL is recognised. The layout test's `V0.message-links-files phone` and `desktop` check that the mock's `cad/ring.stl` is a link that opens the viewer with 1024 triangles drawn, filling the screen and taking every touch.
