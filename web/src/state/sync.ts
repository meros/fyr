// V0.api-http-only: how the device brings its stored copy of each host's state up to date (V0.state-index). api.ts reads
// the host over HTTP; this module decides what to read from what the device holds, and keeps the copy (cache.ts).
//
// The device keeps two kinds of copy, on purpose: the whole snapshot (`state3`, saved by app-connection.tsx) is what
// the list draws at once on start, and each host's own state (`host:<id>`, saved here) is what the next sync diffs
// against, thread by thread.

import { cache, nextHostState } from "./cache.ts";
import { chunks, planSync, type IndexEntry } from "./hostsync.ts";
import { addressable, ref, snapshotOf, type FrontState, type HostResult, type Snapshot } from "../api/hostfeed.ts";
import type { HostId } from "./hostid.ts";
import type { StateDTO } from "./types/state.ts";
import type { Result } from "../api/contract.ts";

/** V0.state-index: threads in one batch fetch, the pause before the next one (the list stays responsive), and how many
 *  batches go by between two saves of the stored state (a cut-off sync keeps what it had by then). */
export const BATCH = 40;
const BATCH_PAUSE_MS = 30;
const SAVE_EVERY = 3;

export type Batch = Pick<StateDTO, "threads"> & { partial: true };

/** A batch's threads over the state the index came with. Only its threads: the rest of a host's state is read once, with
 *  the index (V0.front-live-copy: a batch leaves it out; an older host still sends it). */
const mergeBatch = (state: StateDTO, b: Batch): StateDTO => {
  const byId = new Map(state.threads.map((t) => [t.id, t]));
  for (const t of b.threads) byId.set(t.id, t);
  return { ...state, threads: [...byId.values()] };
};

/** What the sync reads from a host: api.ts's HTTP reads. */
export interface SyncReads {
  /** The host's state with the index of its threads (`/state?index=1`); a host from before the index answers its whole
   *  state, without one. */
  index(host: HostId): Promise<Result<StateDTO & { partial?: boolean; index?: IndexEntry[] }>>;
  /** A batch of threads by id. Null when the read fails, or when the host (older than the index) answered its whole
   *  state: the caller then has everything it asked for and more. */
  batch(host: HostId, ids: string[]): Promise<Batch | null>;
}

/** Where each host's copy is kept: the device's IndexedDB (cache.ts); a test gives its own. */
export interface SyncStore {
  hostState(host: HostId): Promise<StateDTO | null>;
  saveHostState(host: HostId, s: StateDTO): Promise<void>;
  pruneEvents(host: HostId, keep: Set<string>): Promise<void>;
}

export interface SyncRun {
  /** False once a newer connection started: what this sync still fetches is stale and stops. */
  current(): boolean;
  /** Each batch the backfill merges, as the whole snapshot, drawn as it arrives. */
  progress(s: Snapshot): void;
}

/** Every host's state for the front `f`, in parallel: the snapshot the store reads, one state per host
 *  (hostfeed.snapshotOf). A host whose state cannot be read is listed and has no records.
 *
 *  V0.state-index: each host lists its threads (id, rev, state); the device compares that with its stored copy
 *  (hostsync.planSync), drops what the host no longer has and draws what it holds at once, then fetches the stale and
 *  missing threads in batches, the ones that wait for the owner first (backfill). Every stored thread carries its own
 *  rev, so a sync that is cut off resumes by the next diff. */
export async function syncHosts(f: FrontState, reads: SyncReads, run: SyncRun, store: SyncStore = cache as SyncStore): Promise<Snapshot> {
  const todo: Todo[] = [];
  const results = await Promise.all(
    addressable(f.hosts).map(async (host, i): Promise<HostResult> => {
      const id = host.id;
      const stored = await store.hostState(id);
      try {
        const r = await reads.index(id);
        if (!r.ok) throw new Error(r.error);
        const { index, ...meta } = r.data;
        if (!index) {
          // A host from before the index answered the whole state.
          const state = nextHostState(stored, meta);
          void store.saveHostState(id, state);
          return { host, state };
        }
        const plan = planSync(stored, index);
        let state = { ...meta, partial: undefined, threads: plan.kept } as StateDTO;
        let want = plan.want;
        // Nothing stored to draw: the first batch comes before the list does, so it is not drawn empty.
        if (!plan.kept.length && want.length) {
          const first = await reads.batch(id, want.slice(0, BATCH));
          if (first) {
            state = mergeBatch(state, first);
            want = want.slice(BATCH);
          }
        }
        if (want.length) todo.push({ i, id, want });
        if (!want.length || plan.gone) void store.saveHostState(id, state);
        void store.pruneEvents(id, new Set(index.map((e) => ref(id, e.id)))); // the timelines of threads that are gone
        return { host, state };
      } catch {
        return { host, state: { now: f.now, user: f.user, threads: [], actions: [], profiles: [], projects: [] } };
      }
    }),
  );
  const snap = snapshotOf(f, results);
  if (!todo.length) return snap;
  void backfill(f, results, todo, reads, run, store);
  return { ...snap, filling: true };
}

type Todo = { i: number; id: HostId; want: string[] };

/** The stale and missing threads of each host, a batch at a time, each merged in and drawn as it arrives, saved every
 *  few batches and at the end. A newer connection or a failed batch ends it; what is stored stays correct. */
async function backfill(f: FrontState, results: HostResult[], todo: Todo[], reads: SyncReads, run: SyncRun, store: SyncStore) {
  const open = new Set(todo); // the hosts whose threads still come
  const draw = () => run.progress({ ...snapshotOf(f, results), ...(open.size ? { filling: true } : {}) });
  await Promise.all(
    todo.map(async (m) => {
      let left = m.want.length;
      let n = 0;
      let unsaved = false;
      for (const ids of chunks(m.want, BATCH)) {
        await new Promise((res) => setTimeout(res, BATCH_PAUSE_MS));
        if (!run.current()) break;
        const b = await reads.batch(m.id, ids);
        if (!b || !run.current()) break;
        results[m.i] = { host: results[m.i].host, state: mergeBatch(results[m.i].state, b) };
        left -= ids.length;
        if (left <= 0) open.delete(m);
        draw();
        unsaved = true;
        if (++n % SAVE_EVERY === 0) {
          void store.saveHostState(m.id, results[m.i].state);
          unsaved = false;
        }
      }
      if (unsaved) void store.saveHostState(m.id, results[m.i].state);
      // A failed batch ends it too: what has not come by now does not.
      if (open.delete(m) && run.current()) draw();
    }),
  );
}
