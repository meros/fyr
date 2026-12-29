// V0.status-today-first: today's numbers on the status page: where they stand, one read, held room, and a quota in words.

import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { act } from "preact/test-utils";
import { ApiContext } from "../src/api/api-context.ts";
import type { Api } from "../src/api/contract.ts";
import { HomeScreen } from "../src/features/inbox/home-ui.tsx";
import { sections } from "../src/features/inbox/inbox-order.ts";
import { quotaWords, type Quota } from "../src/features/providers/quota.ts";
import type { HostUsage } from "../src/features/providers/usage.ts";
import { TH } from "./helpers.ts";
import { mount } from "./dom.ts";

type Answer = { hosts: HostUsage[]; failed: string[] };
const settle = () => act(() => new Promise<void>((r) => setTimeout(r, 0)));
const NOON = new Date(2026, 11, 29, 12, 2).getTime();
const usageOf = (host: string, input: number): HostUsage => ({ hostId: host, host, names: {}, groups: [{ key: { hour: new Date(2026, 11, 29, 10).toISOString().slice(0, 13) }, input }] });

function page(usage: () => Promise<Answer>, now = NOON) {
  const api = { load: () => Promise.resolve([]), quota: () => Promise.resolve([]), usage } as unknown as Api;
  const hosts = [
    { name: "host-a", online: true, id: TH },
    { name: "host-b", online: false },
  ];
  return h(ApiContext.Provider, { value: api }, h(HomeScreen, { sec: sections({}), needs: [], projects: [], profiles: {}, hosts, now, loaded: true, conn: "live", onOpen() {}, onAllNeeds() {}, onRound() {} }));
}

for (const front of ["phone", "desktop"] as const) {
  test(`${front}: the tokens hold their room, then show from one read, after the lead and the host that is down`, async () => {
    let reads = 0;
    let give: (a: Answer) => void = () => {};
    const m = mount(page(() => (reads++, new Promise((r) => (give = r)))), { front });
    try {
      await settle();
      assert.ok(m.find(".st-sum .skel"), "the number's room is held while it is read");
      assert.equal(m.all(".st-sum .st-num").length, 3);
      give({ hosts: [usageOf("host-a", 12_345)], failed: [] });
      await settle();
      assert.match(m.find(".st-sum")!.textContent!, /12k\s*tokens/);
      assert.equal(m.find(".st-sum .skel"), null);
      assert.equal(reads, 1, "one read");
      assert.equal(m.find(".st-chart"), null, "the chart is not built while it is folded");
      const at = (s: string) => m.all(".home *").indexOf(m.find(s)!);
      assert.ok(at(".st-clear") < at(".st-down") && at(".st-down") < at(".st-sum"), "lead, host down, today");
    } finally {
      m.unmount();
    }
  });
}

test("no answer is said, never shown as 0 tokens", async () => {
  for (const bad of [() => Promise.reject(new Error("no")), () => Promise.resolve({ hosts: [], failed: ["host-a"] })]) {
    const m = mount(page(bad), { front: "phone" });
    try {
      await settle();
      assert.match(m.find(".st-sum")!.textContent!, /–\s*tokens: no answer/);
    } finally {
      m.unmount();
    }
  }
});

test("a quota in words: whole windows, a balance, an old reading, and why there is none", () => {
  const say = (q: Partial<Quota>) => quotaWords({ profile: "p", kind: "k", ...q }).map((x) => x.text).join(" · ");
  assert.equal(say({ windows: [{ name: "5 h Gemini", usedPct: 1 }, { name: "7 d", usedPct: 11 }] }), "5 hours, Gemini: 1 % · 7 days: 11 %");
  assert.equal(say({ balance: { amount: 50, currency: "USD" } }), "$50.00 left");
  assert.equal(say({ windows: [{ name: "7 d", usedPct: 7 }], stale: true }), "7 days: 7 % · may be out of date");
  assert.equal(say({ error: "No API key" }), "No API key");
  assert.equal(say({}), "Not read yet");
  assert.equal(quotaWords({ profile: "p", kind: "k", windows: [{ name: "7 d", usedPct: 86 }] })[0].hot, true);
});
