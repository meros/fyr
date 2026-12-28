// SPEC V0.137, V0.queue-in-moving: the threads that wait for a slot are in Moving without you at their own place; the
// queue is numbered by the real place in the host's queue, and the owner reorders it from there.
import { test } from "node:test";
import assert from "node:assert/strict";
import type { HostLoad } from "../src/features/hosts/host-load.ts";
import { flatOrder, sections, SECTIONS, type Arrival } from "../src/features/inbox/inbox-order.ts";
import { trackArrivals } from "../src/features/inbox/still-list.ts";
import { canReorder, queuedRows, queueParts, reorderOwners, slotQueue, withQueue } from "../src/features/inbox/slot-queue.ts";
import { thread } from "./helpers.ts";

const host = (name: string, waiting: { owner: string; kind: string; priority?: boolean }[], held = 2): HostLoad => ({
  host: name,
  cores: 8,
  load: [1, 1, 1],
  cgroups: false,
  threads: [],
  slots: { n: 2, held: Array.from({ length: held }, (_, i) => ({ owner: `h${name}${i}`, kind: "test" })), waiting },
});

test("V0.137: the queue is numbered per host by the real place, priority waiters first and not movable", () => {
  const q = slotQueue([
    host("desk", [
      { owner: "self-deploy", kind: "test", priority: true },
      { owner: "t_a", kind: "build" },
      { owner: "t_b", kind: "e2e" },
    ]),
    host("lab", [{ owner: "t_c", kind: "test" }]),
    host("idle", []),
  ]);
  assert.deepEqual(
    q.map((e) => [e.host, e.owner, e.pos, e.kind, e.priority]),
    [
      ["desk", "self-deploy", 1, "test", true],
      ["desk", "t_a", 2, "build", false],
      ["desk", "t_b", 3, "e2e", false],
      ["lab", "t_c", 1, "test", false],
    ],
  );
  assert.deepEqual(slotQueue([host("desk", [])]), []);
  assert.deepEqual(slotQueue([{ ...host("desk", []), slots: undefined }]), []);
});

test("V0.queue-in-moving: a queued thread is in Moving without you from any section; Your move keeps its own", () => {
  const threads = {
    t_a: thread("t_a", "done", "seen"),
    t_b: thread("t_b", "working", "working"),
    t_n: thread("t_n", "asking", "needs"),
    t_x: thread("t_x", "done", "seen"),
    t_w: thread("t_w", "working", "working"),
  };
  const q = slotQueue([host("desk", [{ owner: "t_b", kind: "test" }, { owner: "t_n", kind: "test" }, { owner: "t_a", kind: "build" }])]);
  const arrivals: Record<string, Arrival> = { t_w: { key: "working", at: 1 }, t_a: { key: "working", at: 2 }, t_b: { key: "working", at: 3 } };
  const sec = sections(threads, q, arrivals);
  assert.deepEqual(
    sec.working.map((t) => t.id),
    ["t_w", "t_a", "t_b"],
    "by arrival, as every Moving row, not by the queue",
  );
  assert.deepEqual(
    sec.seen.map((t) => t.id),
    ["t_x"],
  );
  assert.deepEqual(
    sec.needs.map((t) => t.id),
    ["t_n"],
  );
  assert.deepEqual(
    SECTIONS.map((s) => s.key),
    ["needs", "workspaces", "stopped", "seen", "working", "snoozed", "settled"],
    "no queue section",
  );
  assert.deepEqual(flatOrder(sec), ["t_n", "t_x", "t_w", "t_a", "t_b"]);
  // the reorder block draws the queue's order; Your move is not in it
  assert.deepEqual(
    queuedRows(q, sec.working).map((t) => t.id),
    ["t_b", "t_a"],
  );
  assert.ok(canReorder(q, sec.working));
  assert.ok(!canReorder(q, sec.working.filter((t) => t.id !== "t_a")), "one queued thread shown: nothing to order");
});

test("V0.queue-in-moving: a thread keeps its place in Moving while it goes from running to queued and back", () => {
  const t0 = 1_000_000;
  const a = thread("t_a", "working", "working");
  const b = thread("t_b", "working", "working");
  let arr = trackArrivals({}, { t_a: a, t_b: b }, t0);
  const order = (queued: Set<string>, ta = a) => {
    arr = trackArrivals(arr, { t_a: ta, t_b: b }, t0 + 60_000, queued);
    const q = slotQueue([host("desk", [...queued].map((owner) => ({ owner, kind: "test" })))]);
    return sections({ t_a: ta, t_b: b }, q, arr).working.map((t) => t.id);
  };
  const before = order(new Set());
  assert.deepEqual(order(new Set(["t_a"])), before, "queued: the same place");
  assert.deepEqual(order(new Set(["t_a"]), thread("t_a", "done", "seen")), before, "its turn ended on the wait: still the same place");
  assert.deepEqual(order(new Set()), before, "running again: the same place");
});

test("V0.queue-in-moving: a pinned queued thread is in the pinned block like any other, and still in the queue's order", () => {
  const threads = { t_a: thread("t_a", "done", "seen", { pinnedAt: "2026-11-17T09:00:00Z" }) };
  const q = slotQueue([host("desk", [{ owner: "t_a", kind: "test" }])]);
  const sec = sections(threads, q);
  assert.deepEqual(
    sec.pinned.map((t) => t.id),
    ["t_a"],
  );
  assert.deepEqual(
    queuedRows(q, sec.working).map((t) => t.id),
    ["t_a"],
  );
});

test("V0.137: the section's parts are one per host with a queue; the host shows only when more than one has one", () => {
  const one = queueParts(slotQueue([host("desk", [{ owner: "t_a", kind: "test" }]), host("lab", [])]));
  assert.equal(one.length, 1);
  assert.equal(one[0].label, null);
  const two = queueParts(slotQueue([host("desk", [{ owner: "t_a", kind: "test" }]), host("lab", [{ owner: "t_b", kind: "e2e" }])]));
  assert.deepEqual(
    two.map((p) => [p.host, p.label, p.entries.map((e) => e.owner)]),
    [
      ["desk", "desk", ["t_a"]],
      ["lab", "lab", ["t_b"]],
    ],
  );
});

test("V0.137: withQueue matches entries to the threads shown; a hidden thread keeps its number", () => {
  const q = slotQueue([host("desk", [{ owner: "self-deploy", kind: "test", priority: true }, { owner: "t_a", kind: "test" }, { owner: "t_hidden", kind: "test" }, { owner: "t_b", kind: "e2e" }])]);
  const rows = withQueue(q, { t_a: thread("t_a", "done", "seen"), t_b: thread("t_b", "done", "seen") });
  assert.deepEqual(
    rows.map((r) => [r.entry.owner, r.entry.pos, r.thread?.id ?? null]),
    [
      ["self-deploy", 1, null],
      ["t_a", 2, "t_a"],
      ["t_b", 4, "t_b"],
    ],
  );
});

test("V0.137: a move among the rows shown keeps hidden waiters in their place; priority waiters are never sent", () => {
  const all = ["t_a", "t_hidden", "t_b", "t_c"];
  const shown = ["t_a", "t_b", "t_c"];
  // t_c to the top of what is shown
  assert.deepEqual(reorderOwners(all, shown, 2, 0), ["t_c", "t_hidden", "t_a", "t_b"]);
  // t_a one down
  assert.deepEqual(reorderOwners(all, shown, 0, 1), ["t_b", "t_hidden", "t_a", "t_c"]);
  // nothing moves
  assert.deepEqual(reorderOwners(all, shown, 1, 1), all);
});
