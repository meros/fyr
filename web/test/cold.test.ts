// V0.cold-threads-client: a thread settled more than 7 days ago comes as its row only (`cold: true`). It stays in the
// inbox's Settled and in search, it is stored and synced as the row it is, and the thread the owner opens is read whole
// into memory, never into the store or the device's cache. The board and the home log reach 7 days back.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { act } from "preact/test-utils";
import { boardItems, COLD_MS, finishedSince } from "../src/features/changes/board.ts";
import { coldKey, forgetWhole, readWhole, useWholeThread, wholeOf } from "../src/app/cold.ts";
import { decodeThread } from "../src/api/decode.ts";
import { homeLog } from "../src/features/inbox/home.ts";
import type { FrontState } from "../src/api/hostfeed.ts";
import type { HostId } from "../src/state/hostid.ts";
import { matchesQuery, sections } from "../src/features/inbox/inbox-order.ts";
import { syncHosts, type SyncReads, type SyncStore } from "../src/state/sync.ts";
import type { Change } from "../src/state/types/change.ts";
import type { StateDTO } from "../src/state/types/state.ts";
import type { Thread, ThreadDTO } from "../src/state/types/thread.ts";
import { thread, TH } from "./helpers.ts";
import { mount } from "./dom.ts";
import { declaration, filesMatching, sourceFiles } from "./source.ts";

const NOW = Date.parse("2026-12-13T12:00:00Z");
const ago = (days: number) => new Date(NOW - days * 86400_000).toISOString();
const ch = (p: Partial<Change>): Change => ({ id: "c", key: "k", kind: "code", title: "x", phase: "landed", phaseBy: "observed", createdAt: ago(40), updatedAt: ago(40), ...p });

/** The row a host sends for a thread settled 30 days ago: no tasks, decisions, offers, runs or view. */
const slimRaw = (extra: Partial<ThreadDTO> = {}) =>
  ({
    id: "old",
    rev: 7,
    title: "Fast search",
    cwd: "/x",
    project: "acme",
    attention: { state: "settled", section: "settled", reason: "" },
    pr: { url: "https://example.com/acme/pull/42", number: 42 },
    settledAt: ago(30),
    updatedAt: ago(30),
    changes: [{ id: "c1", key: "k1", kind: "code", title: "fast search", phase: "landed", done: { at: ago(30), by: "observed", reason: "merged" } }],
    cold: true,
    ...extra,
  }) as unknown as ThreadDTO;

test("decode: a cold row reads `cold` and every list it lacks is empty", () => {
  const t = decodeThread(slimRaw(), TH);
  assert.equal(t.cold, true);
  assert.deepEqual([t.tasks, t.decisions, t.offers, t.runs, t.plan, t.outbox], [[], [], [], [], [], []]);
  assert.deepEqual(t.unavailable, {});
  assert.equal(t.changes[0].title, "fast search");
  assert.ok(!("cold" in thread("w", "seen", "seen")), "a warm thread carries no cold key");
});

test("the inbox keeps a cold row in Settled, and search finds it by title, project and PR number", () => {
  const t = decodeThread(slimRaw(), TH);
  assert.deepEqual(sections({ [t.id]: t }).settled.map((x) => x.id), [t.id]);
  for (const q of ["fast", "acme", "#42"]) assert.ok(matchesQuery(t, q), q);
});

test("finishedSince never reaches more than 7 days back; no visit yet is the last 7 days, not everything ever", () => {
  const changes = [ch({ id: "new", done: { at: ago(2), by: "observed", reason: "merged" } }), ch({ id: "old", done: { at: ago(20), by: "observed", reason: "merged" } })];
  const ts = { t: thread("t", "seen", "seen", { changes }) };
  assert.deepEqual(finishedSince(ts, [], null, {}, NOW).map((i) => i.change.id), ["new"]);
  assert.deepEqual(finishedSince(ts, [], ago(60), {}, NOW).map((i) => i.change.id), ["new"], "an old visit is cut to 7 days");
  assert.deepEqual(finishedSince(ts, [], ago(1), {}, NOW).map((i) => i.change.id), [], "a recent visit stays");
  assert.equal(COLD_MS, 7 * 86400_000);
});

test("the board's settled filter leaves cold rows out; they hold no change that needs the owner", () => {
  const cold = decodeThread(slimRaw({ changes: [ch({ id: "c1", done: { at: ago(3), by: "observed", reason: "merged" } })] as never }), TH);
  const warm = thread("w", "settled", "settled", { settledAt: ago(3), changes: [ch({ id: "w1", phase: "review" })] });
  const ts = { [cold.id]: cold, [warm.id]: warm };
  assert.deepEqual(boardItems(ts, [], { settled: true }).map((i) => i.change.id), ["w1"]);
  assert.deepEqual(finishedSince(ts, [], null, {}, NOW).map((i) => i.change.id), []);
});

test("homeLog clamps its window to 7 days", () => {
  const t = thread("t", "settled", "settled", { title: "Recent", settledAt: ago(2) });
  const o = thread("o", "settled", "settled", { title: "Old", settledAt: ago(10), changes: [ch({ id: "c", title: "old merge", done: { at: ago(9), by: "observed", reason: "merged" } })] });
  const log = homeLog({ t, o }, [], NOW - 30 * 86400_000, NOW);
  assert.deepEqual(log.map((e) => e.text), ["Recent"]);
});

const H = "AAAA-1" as HostId;
const front: FrontState = { now: "n", user: "owner", front: { id: H, name: "desk" }, hosts: [{ name: "desk", id: H, online: true }] };
const state = (threads: unknown[]) => ({ now: "n", user: "owner", threads, actions: [], profiles: [], projects: [] }) as unknown as StateDTO;

test("sync stores a cold row as it came and does not read it again while its rev holds", async () => {
  const saved: StateDTO[] = [];
  const store: SyncStore = { hostState: async () => null, saveHostState: async (_h, s) => void saved.push(s), pruneEvents: async () => {} };
  const asked: string[][] = [];
  const reads: SyncReads = {
    index: async () => ({ ok: true, data: { ...state([]), index: [{ id: "old", rev: 7 }] } }),
    batch: async (_h, ids) => (asked.push(ids), { ...state([slimRaw()]), partial: true }),
  };
  await syncHosts(front, reads, { current: () => true, progress: () => {} }, store);
  await new Promise((r) => setTimeout(r, 100));
  assert.deepEqual(asked, [["old"]]);
  const kept = saved.at(-1)!.threads.find((t) => t.id === "old")!;
  assert.equal(kept.cold, true, "stored as the row");
  assert.equal(kept.tasks?.length ?? 0, 0);

  asked.length = 0;
  const again = { ...store, hostState: async () => saved.at(-1)! };
  const snap = await syncHosts(front, reads, { current: () => true, progress: () => {} }, again);
  await new Promise((r) => setTimeout(r, 100));
  assert.deepEqual(asked, [], "the same rev is not read again");
  assert.equal(snap.states[H].threads.find((t) => t.id.endsWith("old"))?.cold, true);
});

test("the opened cold thread is read whole once per rev, into memory only", async () => {
  forgetWhole();
  const row = decodeThread(slimRaw(), TH);
  const calls: string[] = [];
  const full = { ...slimRaw({ cold: undefined }), tasks: [{ id: "t1" }], offers: [{ id: "o1", label: "Deploy" }] } as unknown as ThreadDTO;
  const api = { thread: async (_h: HostId, id: string) => (calls.push(id), await Promise.resolve(), full) };
  const [a, b] = await Promise.all([readWhole(api, TH, row.id, row.rev), readWhole(api, TH, row.id, row.rev)]);
  assert.deepEqual(calls, [row.id], "two opens, one read");
  assert.equal(a, b);
  assert.ok(!a?.cold, "the whole thread is not cold");
  assert.equal(a?.tasks.length, 1);
  assert.equal(wholeOf(row), a, "kept by host, id and rev");
  assert.equal(wholeOf({ ...row, rev: 8 }), undefined, "a newer rev is another read");
  assert.notEqual(coldKey("h", "x", 1), coldKey("h", "x", 2));
  assert.equal(row.tasks.length, 0, "the row itself is untouched");

  const failing = { thread: async () => null };
  forgetWhole();
  assert.equal(await readWhole(failing, TH, row.id, row.rev), null);
  assert.equal(await readWhole(api, TH, row.id, row.rev).then((t) => t?.tasks.length), 1, "a failed read is tried again on the next open");
});

test("the opened thread is the row until its whole copy is read, then the whole copy under the row's id and host state", async () => {
  forgetWhole();
  const row = { ...decodeThread(slimRaw(), TH), hostOffline: undefined };
  const full = { ...slimRaw({ cold: undefined }), tasks: [{ id: "t1" }] } as unknown as ThreadDTO;
  let answer!: (t: ThreadDTO) => void;
  const api = { thread: () => new Promise<ThreadDTO | null>((r) => (answer = r)) };
  const seen: (Thread | undefined)[] = [];
  function Pane({ t }: { t: Thread | undefined }) {
    const opened = useWholeThread(api, t);
    seen.push(opened);
    return h("i", null, `${opened?.tasks.length ?? "none"} ${opened?.cold ? "cold" : "whole"}`);
  }
  const m = mount(h(Pane, { t: row }));
  try {
    assert.equal(m.text(), "0 cold", "the row while the read runs");
    await act(async () => {
      answer(full);
      await new Promise((r) => setTimeout(r, 0));
    });
    assert.equal(m.text(), "1 whole");
    const last = seen.at(-1)!;
    assert.equal(last.id, row.id, "keyed by the row's id, so the composer stays mounted");
    const warm = thread("w", "seen", "seen");
    m.rerender(h(Pane, { t: warm }));
    assert.equal(seen.at(-1), warm, "a warm thread is drawn as it is");
  } finally {
    m.unmount();
  }
});

test("the whole thread never reaches the store or the device's cache", () => {
  // The module that keeps the whole threads (it declares readWhole) imports no store or cache and writes no storage.
  const keeper = declaration("readWhole").path;
  const code = sourceFiles().find((f) => f.path === keeper)!.code;
  assert.ok(!/from "\.\/(cache|store|sync|host-store)\.ts"/.test(code), `${keeper} imports no store or cache`);
  assert.ok(!/indexedDB|localStorage|sessionStorage|setStore|upsertThread/.test(code), `${keeper} writes no storage and no store`);
  // One hook for both fronts: the shell calls useWholeThread once, and the phone's thread screen and the desktop's pane
  // both draw what it returned.
  const callers = filesMatching(/\buseWholeThread\(/).filter((f) => f !== declaration("useWholeThread").path);
  assert.equal(callers.length, 1, `one caller: ${callers.join(", ")}`);
  const app = declaration("App").code;
  const call = /const (\w+) = useWholeThread\(/.exec(app);
  assert.ok(call, "App keeps the opened thread");
  assert.equal(app.match(/\buseWholeThread\(/g)?.length, 1);
  // It is the open thread of the slices both fronts read (shell-context.tsx useOpen).
  assert.match(app, new RegExp(`\\bshellSlices\\(s, ${call[1]}\\)`), "App gives it to the shared slices");
  assert.match(declaration("shellSlices").code, /\bopen: \{\s+thread: opened,/, "the open thread's slice holds it");
  assert.match(declaration("MThread").code, /\bconst open = useOpen\(\);/, "the phone's thread screen reads it");
  const desk = declaration("DesktopApp").code;
  assert.match(desk, /\{ thread: opened\b[^}]*\} = useOpen\(\);/, "the desktop reads it");
  assert.match(desk, /\bthread=\{opened\}/, "the desktop's pane draws it");
});
