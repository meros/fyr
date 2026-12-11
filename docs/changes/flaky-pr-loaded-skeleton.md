# V0.flaky-pr-loaded-skeleton: layout e2e `PR_LOADED` waits for the PR loading skeleton to clear

→ V0.interaction-keyboard-polish, V0.43. Test only; the app does not change.

(1) **The failure.** After PR #983 (`dca9c547`), `web-layout` failed intermittently on `PR tab with a failing check 360x640 at rest` (hit in merge train `train-983`) with status line `"Checks failing"`, 0 failed checks / Ask buttons, and 0 open review threads instead of the loaded PR detail from GitHub.

(2) **The cause.** PR #983 replaced the PR tab's loading placeholder (`<div class="prv-empty">Loading the PR from GitHub…</div>` in `web/src/pr-ui.tsx`) with a loading skeleton (`<div class="skel-list" role="status" aria-label="Loading the PR from GitHub">`), keeping `.prv-empty.fail` only for error states. `PR_LOADED` in `web/test/layout.e2e.mjs` still checked `!!document.querySelector('.prv .prv-st') && !document.querySelector('.prv .prv-empty')`. Because `.prv-st` renders immediately from the thread's summary PR state and `.prv-empty` is no longer in the DOM while loading, `PR_LOADED` became true before the mock `prDetail` response resolved, allowing `navigate` to settle (under `prefers-reduced-motion: reduce`, `.skel-bar` has no animation) and measure the skeleton instead of the checks and review threads. Other loading changes from #983 (`conversation-ui.tsx` `.skel-conv`, `slash-ui.tsx` `Loading skills…`, disclosure chevrons) are not waited on by old selectors in `web/test/`.

(3) **The fix.** `PR_LOADED` (`web/test/layout.e2e.mjs`) now waits for `!document.querySelector('.prv .prv-empty, .prv .skel-list')`, and `longDesk` also passes `PR_LOADED` for `tab=pr` URLs so desktop long-value PR checks wait for PR details to load too.

Tests: `web/test/layout.e2e.mjs` (`make web-layout`, `make test`).
