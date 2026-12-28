# V0.fullscreen-press-routing: after an HTML preview leaves full screen, a press goes to what is on the screen

→ SPEC 0.5 V0.165 (full screen for previews and the live view), V0.fs-flake-log, V0.fix-flakes. No rule change.

**The situation.** The owner zooms an HTML preview or the live view in full screen, leaves with Escape, Close or Back,
and presses a button in the thread. Sometimes nothing happened, for seconds or longer, although the thread looked right.

**How it was found.** The layout check `V0.165 fullscreen desktop: the HTML preview does not fill the screen` failed now
and then, always with a press missing from the page's log. A loop of the section with a log in the preview's frame too
showed two causes, both in how Chrome (159) routes input. The preview is a sandboxed page in its own process, so the
browser decides which process gets a press, by the areas in the last frame it was given.

1. **A short lag.** Just after full screen ends, `elementFromPoint` in the page already gives the button, but the browser
   still routes by the frame before, where the preview covers the screen. Of 32 presses sent at once, 21 landed in the
   preview. It happens on a page without any of Fyr's code as well, and lasted up to 2.3 s on a loaded machine. The test
   pressed by the page's own answer, so its press could be lost.
2. **A stall.** After a zoom, the browser could go on routing by the full-screen layout for much longer (up to 44 s was
   seen in the headless browser), also on a calm machine. In a windowed Chrome it happened in about 1 to 2 of 100 leaves,
   and a capture of the screen during it showed the thread as it should be: the buttons were there and did nothing. A
   repaint did not end it; anything that moved the frame did. It looks as if the browser loses the update that says where
   the frame takes input, and no new one is sent while that area stays the same. We did not confirm this in Chrome's code,
   and a minimal page did not show the stall.

It was not the button moving, the press helper running out of frames, or the size of the headless window.

**The fix in the client.** Once full screen has ended, the frame takes no pointer for 300 ms and then takes it again
(`useInputAreaResent`, `web/src/features/thread/preview-ui.tsx`). That changes the area twice, so the browser gets it
anew. Nothing moves and nothing is drawn differently. With old and new mixed at random in the same windowed runs: 12
stalls in 981 leaves without it, 0 in 954 with it. Undoing the zoom before the card goes back was tried first and did not
do it (2 in 1,310). Desktop and phone share the code. While the owner types: no focus moves and nothing appears.

**The fix in the test.** `press` moves the pointer to the button first and presses once a move has arrived there. The
move presses nothing and the press is still sent once, so a button that does not work still fails. If the pointer never
arrives, the failure says so. Each way out of the preview also checks that the frame gave its area again; that check fails
on the old client.

**Not covered.** An HTML attachment in the viewer is removed on Close, not put back in a card, so there is no frame left
to do this with. Whether it can stall was not measured.

**Checked.** The section ran 200 times on desktop and phone beside busy loops (3,400 presses) without a failure. Before, it
failed about once in 350 presses under load.
