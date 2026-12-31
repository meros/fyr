# V0.ui-responsiveness: faster thread switching, isolated row renders, and lower style/layout cost on busy hosts

→ V0.fast-thread-switch, V0.app-state-renders, V0.idle-cpu, V0.idle-cpu-away, V0.list-motion, V0.38 (stream batching), V0.rows-quiet. *Amends V0.38 and V0.fast-thread-switch: background thread updates for non-open threads coalesce over 180 ms (and yield 250 ms after a thread opens) and apply in one host-map clone per flush, while updates to the open thread, threads entering Your move, and live events for the open thread stay on the next animation frame. Completes V0.fast-thread-switch's follow-up of drawing long timelines in parts.*

On a busy host (200 threads, 400-event timelines, 20 stream updates/s), thread switching, 15 s clock ticks, 5 s load polls, search typing, and live stream bursts spent most of their time re-rendering unchanged rows, recomputing full-list selectors, forcing style/layout via `:has()` and `getAnimations()`, and mounting all 400 conversation entries synchronously.

(1) **Tail-first progressive conversation mounting & folded-entry LRU (`conversation-ui.tsx`, `thread.tsx`, `file-view-ui.tsx`).** Long conversations mount the newest 24 entries first so the switch paints immediately, then backfill older entries in 160-entry steps after a 120 ms post-paint delay (or immediately when the user scrolls near the top or jumps to an earlier stop). Folded conversation entries are cached in an 8-thread LRU so revisits skip re-folding 400 events; `Conversation`, `EntryView`, and `Prose` are memoized with stable props from `thread.tsx` and minute-granularity clock updates. `useFileLinks` runs in `useEffect` (after paint) instead of invalidating styles in `useLayoutEffect`, and `ResizeObserver` skips `check()` while already pinned to the bottom.

(2) **Background stream coalescing and batched thread upserts (`app-connection.tsx`, `store.ts`).** Stream updates to non-open threads that are not entering Your move coalesce over 180 ms (yielding 250 ms after a thread switch), and live events for timelines not held in memory are dropped before enqueueing. Consecutive `thread` stream updates apply through `upsertThreads`, cloning each touched host's `threads` map at most once per flush instead of once per message.

(3) **Row render isolation across 15 s ticks, 5 s load polls, and search (`row-clock.ts`, `row-ui.tsx`, `inbox.tsx`, `phone-row.tsx`, `load-ui.tsx`, `undeclared-ui.tsx`, `project-ui.tsx`, `ai-search-ui.tsx`, `deploy-ui.tsx`, `app.tsx`, `app-hosts.tsx`, `app-cards.tsx`, `phone.tsx`).**
- `rowClockEqual` lets memoized `DeskRow` and `MRow` skip 15 s clock ticks whenever their rendered age/snooze/wake/working text is unchanged (dropping 200 row renders per tick to ~2).
- `useLoadSelector` with a `WeakMap`-indexed `rowLoadIndex` makes `useRowLoad` and `useRowUndeclared` re-render only rows whose own load/queue/undeclared slice changed on 5 s polls.
- `ThreadTitlesContext` isolates `StartedBy` from unrelated thread updates; `useUsual` skips scanning all threads when no thread's project/profile/host changed.
- `useAiSearch` builds its result map only when results exist and avoids redundant `setPhase` resets on idle; `app-state.tsx` computes `searchList` only while searching and removes duplicate `hideQuiet` passes; `useDeploy` gates its 5 s timer when no deploy is active; `Rail` is memoized with stable callbacks; `MInbox` rAF-throttles scroll handling.

(4) **Hot selector fast paths (`format.ts`, `quiet.ts`, `projects.ts`, `archived.ts`, `rows.ts`, `store.ts`, `still-list.ts`, `filters.ts`, `usual.ts`, `board.ts`).** Hoisted singleton `Intl.Segmenter` and bounded ISO timestamp parsing cache in `format.ts`; `WeakMap` O(1) project indexes in `projects.ts`; cached `anyArchived` checks in `archived.ts`; single-host zero-copy fast path and ASCII `compareId` in `store.ts`; O(1) `NEEDS_RANK` in `rows.ts`; single-pass `activeFilters` in `filters.ts`; identity-preserving `trackArrivals` in `still-list.ts`; zero-allocation `for..in` loops in `quiet.ts`, `usual.ts`, and `board.ts`.

(5) **Style, layout, and animation overhead (`rail-inbox.css`, `phone.css`, `refresh.css`, `cards.css`, `app-util.tsx`, `still-list-ui.ts`, `app-list.tsx`, `motion-ui.tsx`, `composer.tsx`).**
- Replaced per-row and root `:has()` selectors with explicit classes (`.one.has-lead`, `.one.no-meta`, `html.is-phone`, `.m-app.has-bar`, `.cv.has-cp`) and added `content-visibility: auto` with `contain-intrinsic-size: auto 32px` on compact inbox rows.
- `still-list-ui.ts` tracks active FLIP `Animation` handles in a `Set` instead of calling `el.getAnimations()` across every row DOM node, reuses measured `DOMRect`s, and bounds row snapshots to ±1 viewport.
- `app-list.tsx` defers `scrollIntoView` to `requestAnimationFrame` and skips it when the row is already inside `.list`.
- `SlideMark.place` reads layout metrics before writing styles, and `composer.tsx` skips forced `height = "auto"` reflows on single-line typing.

Nothing here takes focus, moves a field, or changes keybindings (U26); both desktop and phone share the same row, store, conversation, and stream pacing changes.

Measured back-to-back on the same host (200 threads × 400 events, 20 updates/s, CPU 4× slower, 8 switches):

| metric | front | before | after |
|---|---|---|---|
| switch time, first (median / max) | desktop | 1281 / 2986 ms | 246 / 492 ms |
| switch time, revisit (median / max) | desktop | 890 / 1921 ms | 413 / 711 ms |
| switch time, first (median / max) | phone | 738 / 2877 ms | 434 / 1192 ms |
| switch time, revisit (median / max) | phone | 639 / 1087 ms | 247 / 879 ms |
| 15 s tick renders (total / rows) | desktop | 2751 / 200 | 144 / 2 |
| 15 s tick renders (total / rows) | phone | 2932 / 200 | 151 / 2 |
| search `"("` renders (total / rows) | desktop | 2321 / 180 | 250 / 0 |
| search `"("` renders (total / rows) | phone | 2673 / 180 | 2133 / 180 |

*Amended by V0.row-placeholder-height: the rows' placeholder sizes leave out the padding (24 px and 38 px).*
