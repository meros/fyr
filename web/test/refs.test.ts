// Decision 0031 slice 2b: a record is named by (host id, record id); the same id on two hosts is two records.
import { test } from "node:test";
import assert from "node:assert/strict";
import { bare, snapshotOf, decodeFront, ref, stampEvent, stampLoad, stampTrains, unrefDeep } from "../src/api/hostfeed.ts";
import { threadEntry } from "../src/features/hosts/heavy-queue.ts";
import { lookupThread } from "../src/features/hosts/host-load.ts";
import { allRecords, allThreads, applySnapshot, initialStore, resolveRef, upsertThread, viewOf } from "../src/state/store.ts";
import type { HostId } from "../src/state/hostid.ts";
import { orderProjects } from "../src/features/projects/projects.ts";
import type { HostInfo } from "../src/features/hosts/hosts.ts";
import type { StateDTO } from "../src/state/types/state.ts";
import type { ThreadDTO } from "../src/state/types/thread.ts";
import { hid } from "./helpers.ts";

const A: HostInfo & { id: HostId } = { id: hid("AAAA-1"), name: "desk", online: true };
const B: HostInfo & { id: HostId } = { id: hid("BBBB-2"), name: "lab", online: true };
/** The snapshot's records as the store keeps them. */
const flatten = (f: typeof front, rs: Parameters<typeof snapshotOf>[1]) => {
  const s = applySnapshot(initialStore(), snapshotOf(f, rs), 0);
  return { threads: Object.values(allThreads(s)), projects: allRecords(s) };
};
const front = decodeFront({ now: "2026-11-17T10:00:00Z", user: "me", front: { id: "AAAA-1", name: "desk" }, hosts: [A, B] });
const st = (title: string): StateDTO =>
  ({ now: "", user: "", threads: [{ id: "t_same", title, rev: 5, projectId: "p_same", project: "P" }], projects: [{ id: "p_same", name: title, parent: "", dirs: [] }], actions: [], profiles: [] }) as unknown as StateDTO;

test("one thread id and one project id on two hosts stay two records in the store", () => {
  const raw = applySnapshot(initialStore(), snapshotOf(front, [{ host: A, state: st("on desk") }, { host: B, state: st("on lab") }]), 0);
  const s = viewOf(raw);
  assert.deepEqual(Object.keys(raw.hosts[A.id].threads), ["AAAA-1/t_same"], "slice 2b: each host keeps its own threads");
  assert.deepEqual(Object.keys(s.threads).sort(), ["AAAA-1/t_same", "BBBB-2/t_same"]);
  assert.equal(s.threads["BBBB-2/t_same"].title, "on lab");
  assert.equal(s.threads["BBBB-2/t_same"].rid, "t_same", "the host's own id is kept for its calls");
  assert.equal(s.threads["BBBB-2/t_same"].projectId, "BBBB-2/p_same", "a project id inside a record is the same host's");
  assert.deepEqual(s.projects.map((p) => p.id).sort(), ["AAAA-1/p_same", "BBBB-2/p_same"]);
  const up = viewOf(upsertThread(raw, { ...(s.threads["AAAA-1/t_same"] as ThreadDTO), title: "changed", rev: 9 }));
  assert.equal(up.threads["AAAA-1/t_same"].title, "changed");
  assert.equal(up.threads["BBBB-2/t_same"].title, "on lab", "a frame of one host does not touch the other's");
});

test("a ref goes to its host bare; only that host's refs are taken off", () => {
  assert.equal(ref("AAAA-1", "t_1"), "AAAA-1/t_1");
  assert.equal(bare("AAAA-1", "AAAA-1/t_1"), "t_1");
  assert.equal(bare("BBBB-2", "AAAA-1/t_1"), "AAAA-1/t_1");
  assert.equal(ref("", "t_1"), "t_1", "a host with no id has no ref");
  assert.deepEqual(unrefDeep("AAAA-1", { id: "AAAA-1/p_1", text: "hello", list: ["AAAA-1/t_1", "x"] }), { id: "p_1", text: "hello", list: ["t_1", "x"] });
});

test("events, load, queue, guard and trains name threads by ref", () => {
  assert.equal(stampEvent({ seq: 1, at: "", subject: "t_1", type: "msg", data: {} }, hid("AAAA-1")).subject, "AAAA-1/t_1");
  const l = stampLoad(
    {
      host: "desk",
      cores: 1,
      load: [0, 0, 0],
      cgroups: true,
      threads: [{ id: "t_1" }, { id: "self-deploy" }],
      slots: {
        held: [{ owner: "t_2", kind: "test" }],
        waiting: [{ owner: "self-deploy", kind: "" }],
        undeclared: [{ thread: "t_3" }],
        guard: {
          short: true,
          max: 8,
          refreezeSec: 60,
          events: [
            { at: "2026-12-01T10:00:00Z", kind: "short" },
            { at: "2026-12-01T10:00:05Z", kind: "freeze", work: "job", thread: "t_4", n: 1 },
          ],
          threads: [{ thread: "t_4", n: 1, frozen: true }],
        },
      },
      queue: [
        { thread: "t_5", state: "queued", class: "yarn check", place: 1, since: "2026-12-01T10:00:00Z" },
        { thread: "self-deploy", state: "running", class: "make test", priority: true, since: "2026-12-01T10:00:00Z" },
      ],
      leftovers: [{ id: "1@1", thread: "t_6", pid: 1, name: "vite", command: "vite", procs: 1, rss: 1, started: "", seen: "", kept: { thread: "t_6", until: "", by: "agent" } }],
    } as never,
    hid("AAAA-1"),
  );
  assert.deepEqual(l.threads.map((t) => t.id), ["AAAA-1/t_1", "self-deploy"]);
  assert.equal(l.slots!.held[0].owner, "AAAA-1/t_2");
  assert.equal(l.slots!.waiting[0].owner, "self-deploy");
  assert.equal(l.slots!.undeclared![0].thread, "AAAA-1/t_3");
  assert.equal(l.slots!.guard!.events![0].thread, undefined);
  assert.equal(l.slots!.guard!.events![1].thread, "AAAA-1/t_4");
  assert.equal(l.slots!.guard!.threads![0].thread, "AAAA-1/t_4");
  assert.equal(l.queue![0].thread, "AAAA-1/t_5");
  assert.equal(l.queue![1].thread, "self-deploy");
  assert.equal(threadEntry([l], "AAAA-1/t_5")?.entry.class, "yarn check");
  assert.equal(l.leftovers![0].thread, "AAAA-1/t_6");
  assert.equal(l.leftovers![0].kept!.thread, "AAAA-1/t_6");

  const trArr = stampTrains([{ name: "train-1", members: [{ number: 1, pr: "u", thread: "t_7" }] }], hid("AAAA-1")) as { members: { thread: string }[] }[];
  assert.equal(trArr[0].members[0].thread, "AAAA-1/t_7");
  const trWrap = stampTrains({ host: "AAAA-1", trains: [{ name: "train-1", members: [{ number: 1, pr: "u", thread: "t_8" }] }] }, hid("AAAA-1")) as { trains: { members: { thread: string }[] }[] };
  assert.equal(trWrap.trains[0].members[0].thread, "AAAA-1/t_8");
});

test("lookupThread always returns a human-readable name, never a raw thread id", () => {
  const visible = { "AAAA-1/t_1": { title: "Fix login timeout", project: "CAD" }, "AAAA-1/t_blank": { title: "", project: "CAD" } };
  const all = { ...visible, "BBBB-2/t_hidden": { title: "Hidden host job", project: "Ops" } };
  assert.deepEqual(lookupThread("AAAA-1/t_1", visible, all), { title: "Fix login timeout", project: "CAD" });
  assert.deepEqual(lookupThread("AAAA-1/t_blank", visible, all), { title: "Untitled thread", project: "CAD" });
  assert.deepEqual(lookupThread("BBBB-2/t_hidden", visible, all), { title: "Hidden host job", project: "Ops", gone: true });
  assert.deepEqual(lookupThread("AAAA-1/t_missing", visible, all), { title: "Unknown thread", gone: true });
  assert.deepEqual(lookupThread("self-deploy", visible, all), { title: "Fyr's own tests" });
});

test("a link names the host's own id: it finds the one record that has it, and none when two do", () => {
  const flat = flatten(front, [{ host: A, state: st("a") }, { host: B, state: { ...st("b"), threads: [{ id: "t_only", title: "x", rev: 1 }, { id: "t_same", title: "y", rev: 1 }] as never } }]);
  assert.equal(resolveRef(flat.threads, "t_only"), "BBBB-2/t_only");
  assert.equal(resolveRef(flat.threads, "t_same"), "t_same", "two hosts have it: refused");
  assert.equal(resolveRef(flat.threads, "AAAA-1/t_same"), "AAAA-1/t_same");
});

test("a project order saved before refs still places the projects", () => {
  const flat = flatten(front, [{ host: A, state: st("a") }, { host: B, state: st("b") }]);
  assert.deepEqual(orderProjects(flat.projects, ["BBBB-2/p_same"]).map((p) => p.id), ["BBBB-2/p_same", "AAAA-1/p_same"]);
  assert.equal(orderProjects(flat.projects, ["p_same"]).length, 2);
});
