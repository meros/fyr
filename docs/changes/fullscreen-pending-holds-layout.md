# V0.fullscreen-pending-holds-layout: the front holds while a full-screen request is on its way

→ V0.fullscreen-holds-layout, SPEC 0.5 V0.165, V0.merge-brief-compare.

**The bug.** Compare on a merge card (and, more rarely, an image or a preview) sometimes made the whole Fyr window full
screen with no viewer in it. On a window at phone width, full screen widens the page past the phone breakpoint.
V0.fullscreen-holds-layout made `usePhone` ignore the breakpoint while `document.fullscreenElement` is set, but the
browser may resize the window and report the media query change before it sets that element. Then the front switched
from phone to desktop, the viewer that had just opened was rebuilt with it and lost its state, and only the window's
full screen was left.

**The fix.** `requestFullscreen` (`web/src/fullscreen.ts`) counts a request until its promise settles, and
`fullscreenHeld()` is true while one is on its way or the browser is full screen; `usePhone` holds on that. A request
the browser refuses sends its own event, so the front reads the width again; it is not a `fullscreenchange`, which
would close the in-app layer that opened in its place.

While the owner types: nothing new appears; this only keeps a viewer the owner opened with a press from vanishing.

**Test.** The layout test's V0.165 phone section holds back the real request by 400 ms, widens the viewport while it
is on its way, and checks that the phone front and the image viewer are there once full screen comes. It fails
without the fix (full screen on, viewer gone).
