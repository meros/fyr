# V0.web-store-split: the web store keeps its reducers; the inbox order, undo and snooze presets are modules of their own

→ a refactor; amends no rule. No rule change.

`web/src/store.ts` held the store's reducers and caches and, beside them, three things that do not touch the store: how the inbox sorts and groups threads, the undo of deferred actions, and the snooze presets (which `snooze.ts` imported back from it).

1. `inbox-order.ts`: the sections and their keys, each section's order, the flat j/k order, search, the settle sweeps and the bulk settle.
2. `undo.ts`: the undo entry, its words and the commands that undo it.
3. `snooze.ts` holds the timed presets beside the rest of the snooze list.
4. A pure move: no function changed, and every importer names the module the function now lives in.
