# V0.app-state-renders: an update of one thread, a key in the search or a dialog re-renders one row, not every row

→ amends nothing a screen shows. The shell kept all of its state in one hook (`app-state.tsx`) and no component was memoized, so every update of the store, every key typed in the search and every 15 s tick re-rendered the whole tree, each inbox row with it. On a long list that is most of the work the page does.

1. **Measured first.** `web/scripts/render-count.mjs [threads]` serves `web/dist` in mock mode with `&many=<n>` (the inbox padded to that many open threads with copies of the fixture's) and `&renders=1` (`src/mock/mock-renders.ts` counts every component render through Preact's render hook), in headless Chrome at desktop (1280×800) and phone (390×844) size. It counts what one live thread update (`__fyrMockTouch`, as the host's stream sends one), the 15 s tick and two keys in the search re-render. A measurement, not a test: nothing fails on a number. `RENDER_DIST` serves another build (`node scripts/build.mjs --dev --out <dir>` keeps the component names; `RENDER_TOP=1` prints the most rendered).
2. **The rows are memoized** (`inbox.tsx` `NeedsRow`/`OneRow`, `phone-row.tsx` `MRow`). A row renders when its thread object, the clock, its mark, its pick or its guest note changes. Its open handler is one function for the list's life (`latest.ts` `useLatest`); the phone row's swipe, long press and tap read the phone's props when they run (`useLive`), so a row that did not re-render still acts on the current screen and picks. The desktop's rows now have a key (the thread's id), so a search that removes rows above one does not hand its place to another thread.
3. **What the rows read keeps its identity across a thread's update.** `viewOf` rebuilds the projects and stalls only when a host's projects, stall, the host list or the order changes (a thread update gave the hosts a new object, which rebuilt them); `profilesByHost` returns the same object while every host keeps its profiles; the Directory context is memoized on the projects and the filter, and the thread map that "from <parent>" links read is its own context (`ThreadsContext`).
4. **The dialogs and their targets are one reducer** (`dialog-state.ts`): which dialog is open, Snooze's threads, the picker's threads, the handover's thread and whether it is "Hand over all", and Settings' page. Each open names its targets in the same step. Closing a dialog now always clears "Hand over all"; before, only the dialog's own Close did, so a handover opened from the context menu after an Escape-closed "Hand over all" opened as "all" again.
5. **The search query stays in the shell's state.** With the rows memoized, a key re-renders the list's frame and the rows that come or go, not the rows that stay; moving the query out would change who owns the phone search's query for no further gain.

Focus and typing do not change: nothing here moves focus, replaces a field or reorders what a key does (U26).

Counts with 200 open threads (`node scripts/render-count.mjs 200`, dev build), before → after:

| front | update | components | rows |
|---|---|---|---|
| desktop | one thread update | 2558 → 207 | 200 → 1 |
| desktop | 15 s tick | 2558 → 2759 | 200 → 200 |
| desktop | search `(` (200 → 180 rows) | 4559 → 280 | 360 → 0 |
| desktop | search `(1` (180 → 91 rows) | 2418 → 246 | 182 → 0 |
| phone | one thread update | 2882 → 332 | 200 → 1 |
| phone | 15 s tick | 2882 → 3083 | 200 → 200 |
| phone | search `(` (opens 180 hits) | 4791 → 2641 | 360 → 180 |
| phone | search `(1` (180 → 91 hits) | 2384 → 29 | 182 → 0 |

The tick still re-renders every row: each shows its age, which the tick moves; it costs one memo wrapper per row more than before. The phone's first key mounts its hits, so those 180 rows are new, not re-rendered.
