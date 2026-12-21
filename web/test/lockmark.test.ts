// V0.readonly-client: the front's state says whether this device is read-only, and the store keeps it for the lock mark.
import { test } from "node:test";
import assert from "node:assert/strict";
import { decodeFront, snapshotOf } from "../src/hostfeed.ts";
import { applySnapshot, initialStore } from "../src/store.ts";

test("the front's readOnly reaches the store, and its absence clears it", () => {
  const raw = { now: "2026-12-21T10:00:00Z", user: "owner", front: { id: "F", name: "front" }, hosts: [] };
  const on = decodeFront({ ...raw, readOnly: true });
  assert.equal(on.readOnly, true);
  const s = applySnapshot(initialStore(), snapshotOf(on, []), Date.now());
  assert.equal(s.readOnly, true);
  const off = applySnapshot(s, snapshotOf(decodeFront(raw), []), Date.now());
  assert.equal(off.readOnly, false);
  assert.equal(decodeFront({ ...raw, readOnly: "yes" }).readOnly, undefined, "only true counts");
});
