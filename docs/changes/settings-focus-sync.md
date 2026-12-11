# V0.settings-focus-sync: Settings moves focus on commit instead of from a deferred rAF, fixing a focus steal after ↓ in the nav

→ V0.119, V0.settings-calm. Amends no user-facing rule; fixes a race in `Settings` (`web/src/settings/settings-ui.tsx`) that surfaced as a flake in the layout test's `V0.119 settings` check.

**The flake.** In CI (8 parallel tabs), `V0.119 desktop: ↓ in the nav does not move to Projects ({"page":"projects"})` failed once out of 8820 checks. The test had just clicked `providers` at the end of its page-size loop, settled, focused `.stn-i[data-page=providers]`, and pressed `ArrowDown`. The page moved to `projects`, but `document.activeElement` was no longer `.stn-i[data-page=projects]`.

**Root cause.** `Settings` moved focus to the new page's heading (`<h2>`) inside a `useEffect` that scheduled an uncancelled `requestAnimationFrame` (`web/src/settings/settings-ui.tsx`), and tracked keyboard nav picks with a single boolean ref (`byKeys`). Preact flushes `useEffect` after paint (`rAF` → `setTimeout`), and `settle()` in `web/test/layout.e2e.mjs` finishes after one quiet frame of at least 16 ms. When a frame under load took 16 ms or more, `settle()` could return before the click's deferred effect and `requestAnimationFrame` had finished. Two races then stole focus after `ArrowDown` focused `.stn-i[data-page=projects]`:

1. If the click's `useEffect` ran before `ArrowDown`, its uncancelled `requestAnimationFrame` fired on the next frame and focused `.stp-h h2` (now `"Projects"`).
2. If the click's `useEffect` had not flushed yet when `ArrowDown` set `byKeys.current = true` and triggered the `projects` render, Preact flushed the pending `providers` effect before rendering `projects`; that effect consumed `byKeys.current`, leaving it `false` for the `projects` effect, which then focused `<h2>Projects</h2>`.

**How it was confirmed.** Instrumenting `HTMLElement.prototype.focus` in headless Chrome against `web/dist` and stalling the frame after `settle()` registered its `rAF` (20 ms, so `settle()` returned after 1 frame as under 8-tab CI load) reproduced the exact failure 8 of 20 times (`{"page":"projects"}` with `document.activeElement` on `<h2>Projects</h2>` ~10 ms after `ArrowDown` focused the `projects` nav button). With the fix, the same harness passed 50 of 50 times with `<h2>Providers</h2>` focused synchronously before `settle()` returned.

1. `Settings` moves focus (and resets `scrollTop`) in `useLayoutEffect` synchronously on commit, with no deferred `requestAnimationFrame`. Focus is already in place before paint and before any subsequent keyboard event can run, and child sub-pages that focus a field in `useEffect` are no longer clobbered a frame later.
2. `byKeys` holds the target `PageId | null` picked from the keyboard rather than a bare boolean, so a keyboard pick applies only to its own page and is cleared on every transition.
3. `V0.119 settings` in `web/test/layout.e2e.mjs` adds a direct check that clicking `providers` and pressing `ArrowDown` immediately (without waiting for `settle()`) leaves focus on `.stn-i[data-page=projects]` across subsequent animation frames.
