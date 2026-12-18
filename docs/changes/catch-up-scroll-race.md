# V0.catch-up-scroll-race: update sticky-bottom state synchronously on scroll so tail backfill never yanks the view back to the end

→ V0.ui-responsiveness, V0.catch-up; amends no rule.

**The flake.** In CI on a loaded runner, `V0.catch-up phone` timed out waiting for the catch-up block to dismiss after scrolling to the top of `t_jumps` (`timed out after 10000 ms of polls waiting for the block gone after scrolling past it`). The same race also affected a real user scrolling up around 120 ms after opening a long conversation:

1. `V0.ui-responsiveness` added progressive tail-first mounting (`TAIL_INITIAL = 24`, `TAIL_BACKFILL_DELAY_MS = 120`) and throttled `onScroll` through `scheduleCheck()`, which deferred `check()` to `requestAnimationFrame` without updating `stick` synchronously.
2. `t_jumps` has 42 paced entries (`startIdx = 18 > 0`), so opening it schedules the 120 ms tail-backfill timer (`step()` -> `rAF` #1).
3. When a scroll upward (`scrollTop = 0`, `scroll` event) arrives after `step()` queues `rAF` #1 and before `rAF` #2 (`check()`) runs, `stick` is still `true`:
   - `step()` skips capturing the scroll-from-bottom anchor (`prevScrollBottom`).
   - Mounting the older entries triggers the scroll layout effect (or `ResizeObserver`), which sees `stick === true` and snaps `el.scrollTop = 1e9`, yanking the view back to the bottom.
   - `rAF` #2 then runs `check()` at the bottom (`atEnd === true`, `wasAway === false`), so `goneByScroll` returns `null` and the catch-up block stays stuck.

**How it was confirmed.** Counting `t_jumps` entries confirmed `42` entries (`startIdx = 18`). Running `V0.catch-up` alone passed, and under 12 busy loops on 8 CPUs the normal `QUIET_MS = 16` settle window still tended to finish before 120 ms. Deterministically firing the test's exact scroll (`c.scrollTop = 0; c.dispatchEvent(new Event('scroll'))`) immediately after the 120 ms timer queued `rAF` #1 reproduced the failure 100% of the time against the unfixed bundle (`scrollTop` yanked back to `3409`, `atEnd: true`, `.cu` stuck). With the fix, the exact same interleaving preserves the scrolled-up offset (`scrollTop: 2040`, `atEnd: false`) and dismisses `.cu` immediately; `V0.catch-up` passed 10 of 10 runs under 12 busy loops, and `V0.conversation-jumps`, `V0.scroll-to-bottom`, `V0.38`, and `V0.32` (`FYR_LAYOUT_TIMING=1`) all passed.

1. Extracted the sticky-bottom state helpers into `web/src/scroll-stick.ts` (`isAtEnd`, `syncStickOnScroll`, `captureBackfillAnchor`, `applyScrollLayout`, `resetScrollStick`) and wired `.convo`'s `onScroll` to call `syncStickOnScroll` synchronously before `scheduleCheck()`.
2. Guarded `step()`'s `rAF` against already-completed backfills (`startIdxRef.current <= 0` / `curCount >= entries.length`), reset `prevScrollBottom` on thread switch, and updated `ResizeObserver` to call `checkRef.current()`.
3. Kept `applyScrollLayout` free of layout reads when `stick` is `true` so `V0.38` streaming updates still do not force layout.
4. Added unit tests in `web/test/scroll-stick.test.ts` covering the backfill `rAF` race, the `ResizeObserver` race, the `V0.38` zero-read invariant, and the `conversation-ui.tsx` wiring.
