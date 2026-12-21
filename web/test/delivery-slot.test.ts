// V0.delivery-slot: the inbox row's PR slot is a delivery slot. Open work keeps its PR chip; a settled thread shows what
// it delivered and where.
import { test } from "node:test";
import assert from "node:assert/strict";
import { deliveryChip } from "../src/delivery.ts";
import type { Change, Delivery } from "../src/types.ts";
import { thread } from "./helpers.ts";

const at = "2026-12-20T10:00:00Z";
const change = (x: Partial<Change>): Change => ({ id: "c_1", key: "k", kind: "code", title: "Fix", phase: "review", phaseBy: "observed", createdAt: at, updatedAt: at, ...x });
const settled = (delivery: Delivery, extra: Record<string, unknown> = {}, why = "") => thread("a", "done", "settled", { settledAt: at, settle: { delivery, why }, ...extra });

test("a settled thread shows its delivery's kind word and ref, with the proof and why in the title", () => {
  const c = deliveryChip(settled({ kind: "pushed", ref: "a1b2c3d4e5f6", proof: "a1b2c3d on origin/main" }, {}, "pushed to main"));
  assert.ok(c);
  assert.equal(c.text, "pushed a1b2c3d");
  assert.equal(c.proof, "a1b2c3d on origin/main");
  assert.equal(c.title, "pushed a1b2c3d4e5f6 (a1b2c3d on origin/main)\npushed to main");
  assert.equal(c.cls, "merged");
});

test("a merged PR reads as its number and links to the PR", () => {
  const pr = { url: "https://github.com/acme/web/pull/1166", number: 1166, state: "MERGED" } as Change["pr"];
  const c = deliveryChip(settled({ kind: "merged", ref: "PR #1166", proof: "landed" }, { changes: [change({ phase: "landed", pr })] }));
  assert.equal(c?.text, "merged #1166");
  assert.equal(c?.href, "https://github.com/acme/web/pull/1166");
});

test("a URL is a link, a thread id names the thread and opens it, a Run card id is left out", () => {
  const sent = deliveryChip(settled({ kind: "sent", ref: "https://github.com/acme/web/issues/12" }));
  assert.equal(sent?.text, "sent #12");
  assert.equal(sent?.href, "https://github.com/acme/web/issues/12");
  assert.equal(sent?.proof, "");
  assert.equal(deliveryChip(settled({ kind: "sent", ref: "https://example.com/post/1" }))?.text, "sent example.com");

  const hand = deliveryChip(settled({ kind: "handoff", ref: "t_1c467b354d7b30ec", proof: "thread exists" }), { t_1c467b354d7b30ec: "Adapter seam" });
  assert.equal(hand?.text, "handoff Adapter seam");
  assert.equal(hand?.thread, "t_1c467b354d7b30ec");
  assert.equal(hand?.cls, "");

  assert.equal(deliveryChip(settled({ kind: "ran", ref: "a_9f8e7d6c5b", proof: "exit 0" }))?.text, "ran");
  assert.equal(deliveryChip(settled({ kind: "wrote", ref: "docs/notes.md", proof: "1.2 kB" }))?.text, "wrote notes.md");
  assert.equal(deliveryChip(settled({ kind: "answered" }))?.text, "answered");
});

test("open work keeps the slot, and a thread that is not settled or named no delivery shows none", () => {
  const open = { url: "https://github.com/acme/web/pull/7", number: 7, state: "OPEN" } as Change["pr"];
  assert.equal(deliveryChip(settled({ kind: "answered" }, { changes: [change({ pr: open })] })), null);
  assert.equal(deliveryChip(settled({ kind: "answered" }, { changes: [change({ phase: "working" })] })), null);
  assert.equal(deliveryChip(thread("a", "done", "seen", { settle: { delivery: { kind: "answered" } } })), null);
  assert.equal(deliveryChip(thread("a", "done", "settled", { settledAt: at })), null);
});
