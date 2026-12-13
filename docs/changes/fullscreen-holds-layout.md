# V0.fullscreen-holds-layout: the phone or desktop front holds while the browser is full screen

→ SPEC 0.5 V0.165 (full screen for previews and the live view), V0.14 (the phone breakpoint).

**The bug.** Full screen on an HTML preview sometimes made the whole Fyr window full screen instead of the page. It
happened when the window was at phone width (760 px or less), or on a phone turned on its side. Full screen gives the
page the whole screen, so the viewport crossed the phone breakpoint just as the preview went full screen. `usePhone`
followed the media query, the app switched from the phone front to the desktop front and rebuilt its tree, and the
element that was full screen (the preview's figure) was removed. The browser then left element full screen, and the
window could stay full screen on the page itself, now in the desktop front. The image viewer and the live view had
the same weakness, because the viewer and the live view are rebuilt with the front.

**The fix.** `usePhone` ignores the breakpoint while `document.fullscreenElement` is set, and reads it again on
`fullscreenchange`, so the front follows the width again once full screen ends. The in-app layer without the
Fullscreen API (iPhone) does not change the viewport and is not affected.

**Test.** The layout test's V0.165 phone section widens the viewport while an HTML preview is full screen, as full
screen does on a narrow window, and checks that the phone front, the card's layer and the element full screen all
stay, and that Close goes back to the phone's thread. It fails without the fix.
