# V0.zoom-double-tap-flake: the layout test's V0.165 phone double tap sends both taps together

→ a test only; amends no rule.

**The flake.** In a full layout run on a heavily loaded host (calibrated at about 9x), `V0.165 image zoom phone: a double tap at fit does not zoom the image` failed with `{"ok":false,"gap":589}`. The viewer counts two taps as a double tap when they come within 300 ms and 30 px (`doubleTap` in `web/src/zoom.ts`). The test sent the two taps as four separate awaited `Input.dispatchTouchEvent` calls. Each call waits for a round trip through a busy browser, and the gap between the taps was the time of the second and third calls. When those took more than 300 ms, the page saw two lone taps. The test tried the gesture up to five times, but a busy enough host stretched every try. Then the image stayed zoomed, so the next check's double tap zoomed it out instead of in, and that check failed as well.

**How it was confirmed.** The section passed alone on its own (`FYR_LAYOUT_ONLY="V0.165" FYR_LAYOUT_TIMING=0`, 2 of 2). Beside 16 busy loops on 8 CPUs, the old test failed 2 of 6 runs. The page recorded tap gaps of 355 and 617 ms (and 170 and 221 ms in the follow-on check, which ran on a still-zoomed image). The app handled every double tap it actually received, so the test was at fault, not the client.

1. The four touch events go out together with `Promise.all`, as the V0.184 resizer's `dblclick` already does. CDP handles them in order, so the browser still sees start, end, start, end. Load can no longer put a round trip between the taps. Under the same 16 busy loops, with the retry loop turned off, the page saw gaps of 0 to 1 ms, and 8 of 8 runs passed.
2. The retry loop is gone, since nothing is left to retry. A failure still reports the gap the page recorded.
