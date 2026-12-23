// V0.quota-account-out: threads waiting on one account's quota are found together for one Hand over, an idle thread
// on an out account says a message now waits, and a kept message reads as kept until the reset sends it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { accountOutUntil, quotaPeers } from "../src/features/thread/handover.ts";
import { buildConversation, deliveryLabel, type Item } from "../src/features/thread/conversation.ts";
import { thread } from "./helpers.ts";

test("the threads waiting on one account are each other's peers, on its host only", () => {
  const a = thread("a", "waiting", "working", { profile: "agy", quotaAccount: "a_1" });
  const b = thread("b", "waiting", "working", { profile: "agy-pro", quotaAccount: "a_1" });
  const c = thread("c", "waiting", "working", { profile: "claude", quotaAccount: "a_2" });
  const d = thread("d", "seen", "seen", { profile: "agy" });
  const all = { a, b, c, d };
  assert.deepEqual(quotaPeers(a, all).map((x) => x.id), ["b"]);
  assert.deepEqual(quotaPeers(c, all), []);
  assert.deepEqual(quotaPeers(d, all), []);
});

test("an idle thread on an out account knows until when, a running one and a passed time do not", () => {
  const now = Date.parse("2026-11-28T13:44:00Z");
  const until = "2026-11-28T13:58:00Z";
  assert.equal(accountOutUntil(thread("t", "seen", "seen", { profile: "agy", quotaOut: { profile: "agy", until } }), now), Date.parse(until));
  assert.equal(accountOutUntil(thread("t", "working", "working", { profile: "agy", running: true, quotaOut: { profile: "agy", until } }), now), null);
  assert.equal(accountOutUntil(thread("t", "seen", "seen", { profile: "agy", quotaOut: { profile: "agy", until } }), Date.parse(until) + 1), null);
  assert.equal(accountOutUntil(thread("t", "seen", "seen", { profile: "claude", quotaOut: { profile: "agy", until } }), now), null);
});

test("a kept message reads as kept, and as sent once the reset sends it", () => {
  const user = (items: Item[]) => items.find((x) => x.kind === "user") as Extract<Item, { kind: "user" }>;
  const kept = [{ seq: 1, at: "2026-11-28T13:44:15Z", subject: "t", type: "user", data: { id: "held-1", text: "go on", held: "quota" } }];
  const k = user(buildConversation(kept, { outbox: ["held-1"] }));
  assert.equal(k.text, "go on");
  assert.equal(deliveryLabel(k), "Kept for the quota reset");
  const sent = [...kept, { seq: 2, at: "2026-11-28T13:58:15Z", subject: "t", type: "user", data: { id: "held-1", text: "go on" } }];
  const items = buildConversation(sent, { outbox: ["held-1"] }).filter((x) => x.kind === "user");
  assert.equal(items.length, 1);
  assert.equal(deliveryLabel(items[0] as Extract<Item, { kind: "user" }>), "Sent");
});
