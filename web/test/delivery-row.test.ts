import { test } from "node:test";
import assert from "node:assert/strict";
import { deliveryLine, deliveryWait, rowDelivery } from "../src/features/thread/delivery.ts";
import { settleLine } from "../src/features/thread/offers.ts";
import type { Delivery } from "../src/state/types/thread.ts";

const text = (d: Delivery, runs?: Parameters<typeof deliveryLine>[1]) => {
  const l = deliveryLine(d, runs);
  return l.lead + (l.link ? (l.link.kind === "thread" ? `<${l.link.id}>` : `<${l.link.name}>`) : "");
};

test("V0.delivery-row: every kind reads in a few words, a thread, a file and a page as links", () => {
  assert.equal(text({ kind: "merged", ref: "PR #12", proof: "landed" }), "Merged PR #12");
  assert.equal(text({ kind: "merged", ref: '"Fix the build"' }), "Merged Fix the build");
  assert.equal(text({ kind: "pushed", ref: "abc1234def", proof: "abc1234def on origin/main" }), "Pushed abc1234 to origin/main");
  assert.equal(text({ kind: "ran", ref: "run-1", proof: "exit 0" }, [{ action: "run-1", label: "install it", by: "owner", at: "", ok: true }]), "Ran: install it (exit 0)");
  assert.equal(text({ kind: "ran", ref: "run-9", proof: "exit 0" }), "Ran: run-9 (exit 0)");
  assert.equal(text({ kind: "wrote", ref: "docs/notes.md", proof: "1.2 kB" }), "Wrote <notes.md>");
  assert.deepEqual(deliveryLine({ kind: "wrote", ref: "docs/notes.md" }).link, { kind: "file", path: "docs/notes.md", name: "notes.md" });
  assert.equal(text({ kind: "handoff", ref: "t_6d5fd0de" }), "Handed off to <t_6d5fd0de>");
  assert.equal(text({ kind: "handoff", ref: "the ops team" }), "Handed off to the ops team");
  assert.equal(text({ kind: "sent", ref: "https://example.com/issues/12" }), "Sent: <example.com/issues/12>");
  assert.equal(text({ kind: "sent", ref: "the team channel" }), "Sent: the team channel");
  assert.equal(text({ kind: "answered" }), "Answered");
  assert.equal(text({ kind: "cancelled" }), "Cancelled");
});

test("V0.delivery-row: the row shows a settled thread's delivery and an auto one that waits, never the owner's offer", () => {
  const d: Delivery = { kind: "answered" };
  assert.deepEqual(rowDelivery({ settledAt: "2026-12-21T10:00:00Z", settle: { delivery: d } }), d);
  assert.equal(rowDelivery({ settledAt: "2026-12-21T10:00:00Z" }), null);
  assert.deepEqual(rowDelivery({ settleAsk: { at: "x", delivery: d, auto: true } }), d);
  assert.equal(rowDelivery({ settleAsk: { at: "x", delivery: d } }), null, "a chip the owner presses is Your move's, with its own line");
});

test("V0.delivery-row: an auto delivery says what it waits for, and the settle line says the same", () => {
  const ask = { at: "2026-12-21T10:00:00Z", delivery: { kind: "answered" as const }, auto: true };
  const unread = { settleAsk: ask, activityAt: "2026-12-21T10:00:00Z", view: { seenAt: "2026-12-21T09:00:00Z" } };
  assert.equal(deliveryWait(unread), "settles once read");
  assert.equal(deliveryWait({ ...unread, view: { seenAt: "2026-12-21T11:00:00Z" } }), "settles once nothing waits");
  assert.equal(deliveryWait({ ...unread, pinnedAt: "2026-12-21T10:00:00Z" }), "stays while pinned");
  assert.equal(deliveryWait({ ...unread, settledAt: "2026-12-21T12:00:00Z" }), null);
  assert.equal(deliveryWait({ settleAsk: { ...ask, auto: false } }), null);
  assert.equal(settleLine({ ...unread, settleWhenDone: true, changes: [] }), "settles once read");
  assert.equal(settleLine({ settleWhenDone: true, changes: [] }), "settles when done");
});
