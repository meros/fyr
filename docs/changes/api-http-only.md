# V0.api-http-only: api.ts talks HTTP only; the host sync and the device's copy are sync.ts and app-connection.tsx

→ V0.38, V0.state-index; no behaviour changes. `api.ts` said it was "the only module that talks HTTP" but it also kept the device's copy: it read and wrote each host's stored state (`host:<id>`) while it synced, pruned the timelines of threads a host dropped, and drew the stored snapshot (`state3`) on start.

1. **`web/src/sync.ts`** is the host sync of V0.state-index, moved as it was: the stored copy against the host's index (`hostsync.planSync`), the first batch before the list draws, the backfill a batch at a time, the saves every few batches, the prune. It reads the host through two reads `api.ts` gives it (`/state?index=1`, `/state?ids=`) and keeps the copy in `cache.ts`; a test gives it a store of its own.
2. **The first paint** from the stored snapshot is read in `app-connection.tsx`, beside where that snapshot is saved; a state from the network still replaces it, and one that arrives first is never overdrawn by it.
3. **The two keys stay, on purpose:** `state3` is the whole snapshot the list draws at once, `host:<id>` each host's own state that the next sync diffs against.
4. `api.ts` imports no `cache.ts` and reads no storage; `test/sync.test.ts` holds that and the sync's steps.
