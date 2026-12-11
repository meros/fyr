# V0.lens-esc-commit: the section lens listens for Escape in the commit that draws it

→ amends V0.lens-quiet (the phone's section lens closes on Escape as soon as it shows).

**The flake.** On a host short of memory, `make test` failed once in the layout test's V0.137 phone part, on a PR that does not touch the inbox: `timed out … waiting for #m-sec-working .sqmv .mv after a tap on #m-sec-working [data-mk=reorder-queue]`. The same run alone passed.

**What it was.** The check before the tap reads the section lens's entries (`LENS_ITEMS`): it opens the lens, reads it and closes it with Escape. On the phone the lens is a bottom sheet with no key handler of its own. Its Escape listener was added by `MenuButton` in `web/src/lens-ui.tsx` in a `useEffect`, and Preact runs a `useEffect` after a paint. The test waits only until the sheet is in the page, so on a slow page its Escape came between the commit and the effect and was lost. `LENS_ITEMS` gave up waiting for the sheet to close without saying so. The sheet stayed open, and the tap on Reorder queue landed on its scrim and closed it. The Reorder mode never opened. An owner with a keyboard on a phone or tablet could lose an Escape the same way.

**How it was confirmed.** The section alone (`FYR_SECTIONS='^V0\.137$'`) passed 12 of 12 beside one busy loop per CPU, and also with the touch held for 1.2 s, so the tap was not turning into a long press. With the page's CPU throttled 10x (`Emulation.setCPUThrottlingRate`) it failed every time with the same message. A recorder of the page's events showed the tap's `pointerdown`, `touchend` and `click` on `.sheet-back`. The "Sections" sheet was still open 8 s later.

1. `MenuButton` adds its Escape listener in a `useLayoutEffect`, so it is in place in the commit that draws the menu or the sheet. This is the same reason as V0.board-menu-focus.
2. The layout test's `LENS_ITEMS` fails with "the lens did not close on Escape" when the lens is still open after its wait, rather than letting a later step time out on its scrim.

With the page throttled 10x, the old code fails at step 2's check, and the new code passes 3 of 3.
