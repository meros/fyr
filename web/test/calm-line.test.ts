// V0.calm-line-view: the line of work that waits for a calm computer, its words, its presses and the row's "quiet until".
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { calmText, calmWhy, quietNews, type CalmEntry } from "../src/features/hosts/calm-line.ts";
import { CalmLineList } from "../src/features/hosts/calm-line-ui.tsx";
import { stripNews, type HostLoad } from "../src/features/hosts/host-load.ts";
import type { Api } from "../src/api/contract.ts";
import { ApiContext } from "../src/api/api-context.ts";
import { mount, type FakeElement } from "./dom.ts";
import { hid } from "./helpers.ts";

const since = "2026-12-01T10:00:00Z";
const until = new Date(2026, 11, 1, 14, 5).toISOString(); // 14:05 in the reader's zone
const quiet: CalmEntry = { thread: "a", kind: "quiet", state: "quiet", since, until, held: 2 };
const wait: CalmEntry = { thread: "b", kind: "start", state: "waiting", place: 1, since, why: "the computer runs on battery" };
const host = (calm?: CalmEntry[]): HostLoad => ({ host: "host-a", hostId: hid("H-A"), cores: 8, calm }) as HostLoad;

test("each state says what the thread has or wants, and why it waits", () => {
  assert.equal(calmText(quiet), "Has the quiet until 14:05. 2 heavy jobs wait for it.");
  assert.equal(calmText({ ...quiet, held: 1 }), "Has the quiet until 14:05. 1 heavy job waits for it.");
  assert.equal(calmText({ ...quiet, state: "clearing", held: 0 }), "Gets the quiet as soon as the running heavy jobs end.");
  assert.equal(calmText({ ...wait, kind: "quiet", minutes: 3 }), "Wants 3 min of quiet");
  assert.equal(calmText(wait), "Starts work when there is room");
  assert.equal(calmText({ ...wait, kind: undefined }), "Goes on when the computer is calm");
  assert.equal(calmWhy(wait), "Waits: the computer runs on battery");
  assert.equal(calmWhy({ ...wait, why: undefined }), null);
  assert.equal(calmWhy({ ...quiet, why: "x" }), null);
});

test("the row and the strip say a running quiet, and nothing for threads that only wait", () => {
  assert.equal(quietNews(host([quiet, wait])), "quiet until 14:05");
  assert.equal(quietNews(host([wait])), null);
  assert.equal(quietNews(host()), null);
  const strip = (calm?: CalmEntry[]) => stripNews([{ name: "host-a", load: { ...host(calm), slowdown: 1, slots: { total: 1, held: [], waiting: [] } } as unknown as HostLoad }]);
  assert.equal(strip([quiet]), true);
  assert.equal(strip([wait]), false);
});

test("the owner's presses send host.calmLine; Drop needs a second press", async () => {
  const calls: unknown[] = [];
  const api = { command: async (hostId: string, name: string, _t: unknown, args: unknown) => (calls.push([hostId, name, args]), { ok: true }) } as unknown as Api;
  const opened: string[] = [];
  const m = mount(h(ApiContext.Provider, { value: api }, h(CalmLineList, { h: host([quiet, wait]), refresh: () => {}, onOpenThread: (id: string) => opened.push(id) })));
  const button = (thread: string, text: string): FakeElement => {
    const b = m.all(`[data-thread="${thread}"] button`).find((x) => x.text === text);
    assert.ok(b, `${thread} has ${text}`);
    return b;
  };
  const press = async (thread: string, text: string) => {
    m.fire(button(thread, text), "click");
    await new Promise((r) => setTimeout(r));
  };
  try {
    await press("a", "End the quiet");
    await press("b", "Move first");
    await press("b", "Drop");
    assert.equal(calls.length, 2, "the first press on Drop only asks");
    await press("b", "Drop it?");
    assert.deepEqual(calls, [
      ["H-A", "host.calmLine", { thread: "a", action: "end" }],
      ["H-A", "host.calmLine", { thread: "b", action: "first" }],
      ["H-A", "host.calmLine", { thread: "b", action: "drop" }],
    ]);
    assert.equal(m.document.activeElement, m.document.body, "nothing takes the focus");
  } finally {
    m.unmount();
  }
});

test("no section when nobody waits", () => {
  const m = mount(h(CalmLineList, { h: host(), refresh: () => {}, onOpenThread: () => {} }));
  assert.equal(m.all(".hq-calm").length, 0);
  m.unmount();
});
