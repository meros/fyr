# V0.merge-brief-compare: a before/after pair on a merge card opens in a compare viewer: side by side, swipe, fade, blink and the changed pixels marked

→ SPEC 13.2 (the merge brief), V0.merge-brief (3), V0.viewer-zoom (the bar, the pan and zoom), U26 (V0.no-interrupt).

A merge brief's pictures came as before/after pairs side by side, and a press opened them in the image viewer one at a time. To see what changed the owner flicked between two full-screen pictures and compared them from memory: a moved button, a longer line or a colour a shade off was easy to miss, most of all on a phone. A reviewer of a visual change wants the two pictures in one place: laid over each other, swiped across, blinked, and the changed pixels found for them.

(1) **The viewer.** A press on a picture of a pair that has both a before and an after, or the pair's Compare button, opens the compare viewer (`web/src/compare-ui.tsx`) full screen on that pair; a picture without its partner opens the image viewer as before. Its bar has the title, the zoom, the pairs' tabs (desktop, phone) and Close; under it are the five modes and the mode's own controls:
- **Side**: before and after side by side; zoom and pan move both.
- **Swipe** (the first time): after over before, cut at a line the owner drags (anywhere at fit, by its 44 px handle when zoomed; ← → move it, Shift for larger steps).
- **Fade**: after over before, as see-through as a slider says.
- **Blink**: before and after in turn in the same place, at 0.25, 0.5 or 1 s, until paused (paused from the start with reduced motion); a tap, the Before/After button or Space shows the other one.
- **Diff**: the changed pixels marked over a faded after, with "3 % changed · 2 areas"; ‹ › (or n, p) zoom to each changed area in turn. Pixels only the larger picture has are marked in their own colour.

(2) **One frame.** Both pictures lie at the top left of a frame of the larger one's size, so shots of different heights still line up; the frame zooms and pans as one (V0.viewer-zoom: pinch, wheel, double tap, the zoom keys), the same in every mode and both halves, so a mode change keeps the place. Keys while it is open: 1 to 5 the modes, [ ] the pairs, Esc closes. The mode last chosen is kept on the device.

(3) **The difference** (`web/src/image-compare.ts`, pure) is read only when Diff is first chosen, after a frame that says it is working: pixelmatch's YIQ distance with a 0.1 threshold, so compression noise and font smoothing do not count; changed 16 px cells within two cells of each other are one area, at most 99, ordered top to bottom. A picture whose pixels the page may not read, or one larger than 16 megapixels, says so in place of the summary; the other modes work as before. The last six differences are kept, so a mode or pair change back is at once.

(4) **Desktop and phone** share the component. The phone differs in its stylesheet only (touch, no keyboard, a narrow screen): 44 px mode, pair and control buttons, the modes take a row of their own, and Swipe and Side show no hint row; pairs change by their tabs, since a finger drags the swipe line.

While the owner types: nothing here appears or opens by itself. The viewer opens only on the owner's press on a picture or Compare, and its keys work only while it is open; a newer brief changes the card in place as before.

Tests: `web/test/image-compare.test.ts` (no change, a changed pixel and noise under the threshold, areas apart and together, different sizes, the summary, the swipe line under zoom, the view of an area, the modes and stepping), and the layout test's V0.merge-brief sections on desktop and phone (a press opens the compare viewer with five modes and the pairs, Swipe first, 44 px buttons on the phone, nothing past the screen's width, a press on Blink shows the other picture, Diff finds the mock's two areas and Next change zooms to the first).
