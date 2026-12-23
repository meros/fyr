// V0.heavy-queue: the host's one queue of heavy jobs, its words on the row, the header and the host's list, and the
// same component on both fronts. The components render against a fake host (ApiContext) in test/dom.ts.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h, type ComponentChild } from "preact";
import { clockText, entryText, hostQueue, ordinal, threadEntry, waitText, waits, type HeavyEntry } from "../src/features/hosts/heavy-queue.ts";
import { normalizeLoad, type HostLoad } from "../src/features/hosts/host-load.ts";
import type { Api } from "../src/api/contract.ts";
import { ApiContext } from "../src/api/api-context.ts";
import { HeavyQueueList, ThreadHeavy } from "../src/features/hosts/heavy-queue-ui.tsx";
import { LoadRail, LoadSheetBody, refreshLoad } from "../src/features/hosts/load-ui.tsx";
import { ThreadHeavyChip } from "../src/features/thread/thread-load-ui.tsx";
import { mount, withMount, type FakeElement } from "./dom.ts";
import { declaration } from "./source.ts";
import { hid } from "./helpers.ts";

const now = Date.parse("2026-12-01T10:00:00Z");
const ago = (s: number) => new Date(now - s * 1000).toISOString();

test("each state has one line: place, job and estimate", () => {
  const cases: [HeavyEntry, string][] = [
    [{ thread: "a", state: "queued", class: "make test", place: 2, since: ago(30), waitSec: 170 }, "Queued 2nd · make test · ~3 min"],
    [{ thread: "a", state: "held", class: "make test", place: 1, since: ago(30) }, "Held: memory short · make test"],
    [{ thread: "a", state: "running", class: "make test", since: ago(80), mem: 2.1e9 }, "Running · make test · 1:20 · 2.1 GB"],
    [{ thread: "a", state: "running", class: "yarn smoke", since: ago(40), late: true }, "Running, admitted late · yarn smoke · 0:40"],
    [{ thread: "a", state: "paused", class: "make test", since: ago(80) }, "Paused: memory · make test"],
    [{ thread: "a", state: "killed", class: "make test", place: 3, since: ago(80) }, "Killed · reruns when memory recovers · make test"],
    [{ thread: "a", state: "turn", class: "go vet", place: 1, since: ago(5), waitSec: 20 }, "Next after memory recovered 1st · go vet · <1 min"],
    [{ thread: "a", state: "unadmitted", command: "cargo build", since: ago(5), mem: 4e9 }, "Not admitted · cargo build · 4.0 GB"],
  ];
  for (const [e, want] of cases) assert.equal(entryText(e, now), want);
});

test("a queued job with no estimate says no time", () => {
  assert.equal(entryText({ thread: "a", state: "queued", class: "make test", place: 1, since: ago(1) }, now), "Queued 1st · make test");
});

test("ordinals, waits and clocks", () => {
  assert.deepEqual([1, 2, 3, 4, 11, 12, 13, 21, 22, 101, 111].map(ordinal), ["1st", "2nd", "3rd", "4th", "11th", "12th", "13th", "21st", "22nd", "101st", "111th"]);
  assert.equal(waitText(59), "<1 min");
  assert.equal(waitText(60), "~1 min");
  assert.equal(waitText(61), "~2 min");
  assert.equal(waitText(3600), "~1 h");
  assert.equal(waitText(4800), "~1 h 20 min");
  assert.equal(clockText(80), "1:20");
  assert.equal(clockText(3723), "1:02:03");
});

test("the waiting states are the ones the owner can act on", () => {
  const st = ["queued", "held", "turn", "killed", "running", "paused", "unadmitted"] as const;
  assert.deepEqual(
    st.filter((s) => waits({ thread: "a", state: s, since: ago(0) })),
    ["queued", "held", "turn", "killed"],
  );
});

const host = (queue?: HeavyEntry[]): HostLoad => ({ host: "host-a", cores: 8, load: [1, 1, 1], cgroups: true, threads: [{ id: "a", memory: 1 }], queue });

test("the host's list puts the waiting jobs first, in their order, then the rest", () => {
  const h = host([
    { thread: "r", state: "running", class: "make test", since: ago(10) },
    { thread: "b", state: "queued", class: "x", place: 2, since: ago(5) },
    { thread: "a", state: "held", class: "y", place: 1, since: ago(9) },
  ]);
  assert.deepEqual(
    hostQueue(h).map((e) => e.thread),
    ["a", "b", "r"],
  );
  assert.equal(threadEntry([host(), h], "b")?.entry.place, 2);
  assert.equal(threadEntry([h], "zzz"), null);
});

type Call = { host: string; name: string; args: unknown };
/** A fake host reached through ApiContext: its load is `list`, and the commands it is sent are kept in `calls`. */
function fakeApi(list: HostLoad[]) {
  const calls: Call[] = [];
  const api = {
    load: async () => list,
    threadLoad: async () => ({ ok: false, error: "none" }),
    command: async (host: string, name: string, _t: unknown, args: unknown) => {
      calls.push({ host, name, args });
      return { ok: true };
    },
  } as unknown as Api;
  return { api, calls };
}
const withApi = (api: Api, v: ComponentChild) => h(ApiContext.Provider, { value: api }, v);
/** test/dom.ts has no layout; a desktop popover hides when its anchor has no box, so the anchor gets one in view. */
function inView(el: FakeElement): FakeElement {
  el.getBoundingClientRect = () => ({ x: 100, y: 100, left: 100, top: 100, right: 220, bottom: 124, width: 120, height: 24, toJSON: () => ({}) });
  return el;
}
/** Lets the load poll's promise land and its render run. */
const settle = () => new Promise((r) => setTimeout(r, 20));

const busy = (): HostLoad => ({
  host: "host-a",
  hostId: hid("H-A"),
  cores: 8,
  load: [1, 1, 1],
  cgroups: true,
  threads: [{ id: "a", memory: 1 }],
  queue: [
    { thread: "a", state: "queued", class: "make test", place: 1, since: ago(30), waitSec: 170, why: "memory is short" },
    { thread: "b", state: "queued", class: "go vet", place: 2, since: ago(10) },
    { thread: "r", state: "running", class: "yarn smoke", since: ago(40) },
  ],
});

test("desktop and phone headers both carry the one heavy-job chip, and it says the same line on both", async () => {
  // The two thread headers place the same component; the phone's look comes from its front (useFront).
  assert.match(declaration("ThreadPane").code, /<ThreadHeavyChip\b/, "the desktop thread header has the chip");
  assert.match(declaration("MThread").code, /<ThreadHeavyChip\b/, "the phone thread header has the chip");
  const lines: string[] = [];
  for (const phone of [false, true]) {
    const { api } = fakeApi([busy()]);
    const m = mount(withApi(api, h(ThreadHeavyChip, { t: { id: "a", title: "Fix the build" } })), { touch: phone, width: phone ? 390 : 1280, front: phone ? "phone" : "desktop" });
    try {
      await settle();
      const chip = m.one("button.hqc");
      assert.ok(chip.classList.contains("hq-queued"));
      lines.push(chip.text);
    } finally {
      m.unmount();
    }
  }
  assert.equal(lines[0], lines[1]);
  assert.match(lines[0], /^Queued 1st · make test/);
});

test("the row and the host's queue list say the job in the same words", () => {
  const e = busy().queue![1];
  withMount(h(ThreadHeavy, { e, at: now }), (m) => assert.equal(m.one(".tslot").text, entryText(e, now)));
  assert.match(declaration("RowHeavyStatus").code, /<ThreadHeavy\b/, "the shared row says the job's state");
});

test("the host's load body lists the queue with Run now, Cancel and reorder on both fronts", async () => {
  // phone: the load sheet
  {
    const { api } = fakeApi([]);
    withMount(withApi(api, h(LoadSheetBody, { hosts: [{ name: "host-a", load: normalizeLoad([busy()])[0] }] })), (m) => {
      assert.equal(m.all(".hq-r").length, 3);
      assert.equal(m.all(".hq-mv").length, 4, "the two waiting jobs can move up and down");
      assert.equal(m.all(".hq-r").filter((r) => /Run now/.test(r.text)).length, 2, "each waiting job has Run now");
    }, { touch: true, width: 390 });
  }
  // desktop: the rail's popover, opened by a press on the host's meter
  {
    const { api } = fakeApi([busy()]);
    const m = mount(withApi(api, h(LoadRail, null)));
    try {
      await settle();
      assert.equal(m.all(".hq-r").length, 0, "nothing opens by itself");
      m.fire(inView(m.one("button.rldr")), "click");
      assert.equal(m.all(".hq-r").length, 3);
      assert.equal(m.all(".hq-mv").length, 4);
      assert.equal(m.all(".hq-r").filter((r) => /Run now/.test(r.text)).length, 2);
    } finally {
      m.unmount();
    }
  }
});

test("reorder hands the host the waiting jobs in their new order", async () => {
  const orders: string[][] = [];
  const { api } = fakeApi([]);
  const m = mount(withApi(api, h(HeavyQueueList, { h: busy(), actions: true, refresh: () => {}, onReorder: async (o: string[]) => (orders.push(o), null) })));
  try {
    m.fire('[data-thread="a"] button.hq-mv[aria-label$="later"]', "click");
    await settle();
    assert.deepEqual(orders, [["b", "a"]]);
  } finally {
    m.unmount();
  }
});

test("the owner's actions are a press: the host command, nothing that opens or focuses by itself", async () => {
  const list = [busy()];
  const { api, calls } = fakeApi(list);
  const m = mount(withApi(api, h(ThreadHeavyChip, { t: { id: "a", title: "Fix the build" } })));
  try {
    await settle();
    const chip = m.one("button.hqc");
    assert.equal(chip.getAttribute("aria-expanded"), "false", "the chip's card starts closed");
    assert.equal(m.all(".hqpop").length, 0);
    assert.equal(m.document.activeElement, m.document.body, "the chip takes no focus");
    // A new poll changes the words in place; still closed, still no focus.
    list[0] = { ...busy(), queue: [{ ...busy().queue![0], place: 2 }] };
    refreshLoad(api);
    await settle();
    assert.match(m.one("button.hqc").text, /^Queued 2nd/);
    assert.equal(m.one("button.hqc").getAttribute("aria-expanded"), "false");
    assert.equal(m.document.activeElement, m.document.body);
    // The owner's press opens the card; its Run now sends the host its command.
    m.fire(inView(m.one("button.hqc")), "click");
    assert.equal(m.one("button.hqc").getAttribute("aria-expanded"), "true");
    assert.equal(m.document.activeElement, m.document.body, "the open card moves no focus");
    const run = m.all(".hqpop button").find((b) => b.text === "Run now");
    assert.ok(run, "the open card has Run now");
    m.fire(run, "click");
    await settle();
    assert.deepEqual(calls[0], { host: "H-A", name: "host.heavyQueue", args: { thread: "a", action: "front" } });
    assert.equal(m.document.activeElement, m.document.body);
  } finally {
    m.unmount();
  }
});
