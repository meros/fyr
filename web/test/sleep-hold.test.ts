// V0.sleep-hold: a host's held heavy jobs reach its row, the banner says what they wait for, and the banner's order
// puts the owner's freeze and a stall first.
import { test } from "node:test";
import assert from "node:assert/strict";
import { decodeWake, wakeLine } from "../src/features/hosts/wake.ts";
import { decodeHosts, type HostInfo } from "../src/features/hosts/hosts.ts";
import { selectSystemBanner } from "../src/features/hosts/system-banner.ts";

test("a host's sleep hold is decoded from its row, and none is missing", () => {
  const [a, b] = decodeHosts([
    { name: "laptop", online: true, wake: { phase: "waking", wait: "unlock", jobs: 3, since: "2026-12-30T21:00:00Z", until: "2026-12-31T08:06:00Z" } },
    { name: "desk", online: true },
  ]);
  assert.deepEqual(a.wake, { phase: "waking", wait: "unlock", jobs: 3, since: "2026-12-30T21:00:00Z", until: "2026-12-31T08:06:00Z" });
  assert.equal(b.wake, undefined);
  assert.equal(decodeWake({ phase: "" }), undefined);
  assert.equal(decodeWake("x"), undefined);
  assert.deepEqual(decodeWake({ phase: "release", jobs: -1 }), { phase: "release", wait: "calm", jobs: 0 });
});

test("the line says what the jobs wait for, and names the host only when there are several", () => {
  const until = "2026-12-31T08:06:00Z";
  assert.match(wakeLine("laptop", { phase: "waking", wait: "unlock", jobs: 3, until }, false), /^3 heavy jobs wait while the computer wakes up: they go on a minute after you unlock, at the latest at \d\d:\d\d$/);
  assert.match(wakeLine("laptop", { phase: "waking", wait: "calm", jobs: 1 }, true), /^1 heavy job on laptop wait while the computer wakes up: they go on once it has been calm for a minute$/);
  assert.equal(wakeLine("laptop", { phase: "asleep", wait: "sleep", jobs: 2 }, false), "2 heavy jobs stand still while the computer sleeps");
  assert.equal(wakeLine("laptop", { phase: "release", wait: "release", jobs: 2 }, false), "2 heavy jobs go on one by one after the wake");
});

test("the banner shows the held jobs after a freeze and a stall, and not on a frozen host", () => {
  const now = Date.parse("2026-12-31T08:00:00Z");
  const waking: HostInfo = { name: "laptop", online: true, wake: { phase: "waking", wait: "unlock", jobs: 2 } };
  const one = selectSystemBanner({ now, hosts: [waking], stalls: [], dismissedStall: null, deployOnTop: false, deployLine: null });
  assert.equal(one?.kind, "waking");
  const frozen: HostInfo = { ...waking, freeze: { on: true } };
  const two = selectSystemBanner({ now, hosts: [frozen], stalls: [], dismissedStall: null, deployOnTop: false, deployLine: null });
  assert.equal(two?.kind, "frozen");
  assert.equal(two?.extraCount, 0, "a frozen host's held jobs are not a second banner");
  const three = selectSystemBanner({ now, hosts: [waking], stalls: [], dismissedStall: null, deployOnTop: true, deployLine: { text: "New build failed", tone: "fail" } });
  assert.equal(three?.kind, "waking");
  assert.equal(three?.extraCount, 1);
});
