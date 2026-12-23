// V0.freeze-all: a host's freeze reaches its row in the host list and the banner's line.
import { test } from "node:test";
import assert from "node:assert/strict";
import { decodeFreeze, freezeLine } from "../src/features/hosts/freeze.ts";
import { decodeHosts } from "../src/features/hosts/hosts.ts";

test("a host's freeze is decoded from its row, and none is missing", () => {
  const [a, b] = decodeHosts([
    { name: "desk", online: true, freeze: { on: true, since: "2026-12-02T13:20:00Z" } },
    { name: "lab", online: true, freeze: { on: false } },
  ]);
  assert.deepEqual(a.freeze, { on: true, since: "2026-12-02T13:20:00Z" });
  assert.equal(b.freeze, undefined);
  assert.equal(decodeFreeze("x"), undefined);
  assert.deepEqual(decodeFreeze({ on: true }), { on: true });
});

test("the line names the host only when there are several", () => {
  const now = Date.parse("2026-12-02T14:00:00Z");
  const one = freezeLine("desk", { on: true }, false, now);
  assert.match(one, /^All work is frozen: /);
  const many = freezeLine("desk", { on: true, since: "2026-12-02T13:20:00Z" }, true, now);
  assert.match(many, /^All work on desk is frozen since /);
  assert.match(many, /until you unfreeze$/);
});
