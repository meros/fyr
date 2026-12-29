// V0.api-http-only: the host sync (V0.state-index) lives in sync.ts, over api.ts's reads and the device's store; api.ts
// talks HTTP only.
import { test } from "node:test";
import assert from "node:assert/strict";
import { dirname } from "node:path";
import { declaration, sourceFiles } from "./source.ts";
import { syncHosts, type SyncReads, type SyncStore } from "../src/state/sync.ts";
import type { FrontState } from "../src/api/hostfeed.ts";
import type { HostId } from "../src/state/hostid.ts";
import type { StateDTO } from "../src/state/types/state.ts";
import { thread } from "./helpers.ts";

const H = "AAAA-1" as HostId;
const front: FrontState = { now: "n", user: "owner", front: { id: H, name: "desk" }, hosts: [{ name: "desk", id: H, online: true }] };
const state = (threads: ReturnType<typeof thread>[]) => ({ now: "n", user: "owner", threads, actions: [], profiles: [], projects: [] }) as unknown as StateDTO;

function fakeStore(stored: StateDTO | null) {
  const saved: StateDTO[] = [];
  const pruned: Set<string>[] = [];
  const store: SyncStore = {
    hostState: async () => stored,
    saveHostState: async (_h, s) => void saved.push(s),
    pruneEvents: async (_h, keep) => void pruned.push(keep),
  };
  return { store, saved, pruned };
}

test("the stored copy draws at once; a changed thread is read in a batch, a dropped one leaves and its timeline goes", async () => {
  const stored = state([thread("a", "seen", "seen", { rev: 1, title: "A" }), thread("b", "seen", "seen", { rev: 1 }), thread("gone", "seen", "seen", { rev: 1 })]);
  const { store, saved, pruned } = fakeStore(stored);
  const asked: string[][] = [];
  const reads: SyncReads = {
    index: async () => ({ ok: true, data: { ...state([]), index: [{ id: "a", rev: 2 }, { id: "b", rev: 1 }] } }),
    batch: async (_h, ids) => (asked.push(ids), { ...state([thread("a", "done", "needs", { rev: 2, title: "A2" })]), partial: true }),
  };
  const drawn: number[] = [];
  const snap = await syncHosts(front, reads, { current: () => true, progress: (s) => drawn.push(s.states[H].threads.length) }, store);
  assert.deepEqual(snap.states[H].threads.map((t) => t.id.split("/").pop()).sort(), ["a", "b"], "the stored threads the host still has, at once");
  await new Promise((r) => setTimeout(r, 100)); // the backfill
  assert.deepEqual(asked, [["a"]], "only the thread whose rev changed is read");
  assert.equal(drawn.length, 1, "the batch is drawn as it arrives");
  assert.equal(saved.at(-1)?.threads.find((t) => t.id === "a")?.title, "A2", "and kept for the next diff");
  assert.ok(pruned.length === 1 && !pruned[0].has(`${H}/gone`), "the dropped thread's timeline goes");
});

test("a batch with only threads leaves the rest of the state as the index gave it", async () => {
  const { store, saved } = fakeStore(null);
  const profiles = [{ id: "claude" }] as unknown as StateDTO["profiles"];
  const reads: SyncReads = {
    index: async () => ({ ok: true, data: { ...state([]), profiles, index: [{ id: "a", rev: 1 }] } }),
    batch: async () => ({ threads: [thread("a", "done", "needs", { rev: 1 })], partial: true }),
  };
  const snap = await syncHosts(front, reads, { current: () => true, progress: () => {} }, store);
  assert.deepEqual(snap.states[H].profiles.map((p) => p.id), ["claude"]);
  assert.equal(snap.states[H].threads.length, 1);
  assert.deepEqual(saved.at(-1)?.profiles, profiles, "also in the stored copy");
});

test("a newer connection stops the backfill; a host that cannot be read is listed with no records", async () => {
  const { store, saved } = fakeStore(state([thread("x", "seen", "seen", { rev: 1 })]));
  let live = true;
  const reads: SyncReads = {
    index: async () => ({ ok: true, data: { ...state([]), index: [{ id: "x", rev: 1 }, { id: "y", rev: 1 }] } }),
    batch: async () => ((live = false), { ...state([thread("y", "seen", "seen", { rev: 1 })]), partial: true }),
  };
  await syncHosts(front, reads, { current: () => live, progress: () => assert.fail("a stale batch is not drawn") }, store);
  await new Promise((r) => setTimeout(r, 100));
  assert.equal(saved.length, 0, "nothing stale is saved");

  const down = await syncHosts(front, { index: async () => ({ ok: false, error: "unreachable" }), batch: async () => null }, { current: () => true, progress: () => {} }, fakeStore(null).store);
  assert.deepEqual(down.states[H].threads, []);
});

test("the Api talks HTTP only: it keeps nothing on the device", () => {
  // The Api is the folder of the module that declares createApi (its contract, HTTP and stream).
  const dir = dirname(declaration("createApi").path);
  const files = sourceFiles(/\.tsx?$/).filter((f) => dirname(f.path) === dir);
  assert.ok(files.length > 1, `the Api's modules in ${dir}`);
  for (const f of files) {
    assert.ok(!/from "[./]*cache\.ts"/.test(f.code), `${f.path} imports no cache.ts`);
    assert.ok(!/indexedDB|localStorage|sessionStorage/.test(f.code), `${f.path} reads no storage`);
  }
});
