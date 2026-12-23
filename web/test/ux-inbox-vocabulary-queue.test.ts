// Decision 0049 Wave B, Pillar 3 (V0.ux-inbox-vocabulary-queue):
// 1. Linear inbox sections (g1–g6, V0.hold-and-stopped), Finished merges unread + seen with Settle all sweep safety, no 10 s auto-hide, unified ThreadRow.
// 2. Single "Your move" vocabulary across Inbox, Home/Status, Changes board, Catch-up, JumpBar, Invariants, and chips.
// 3. Unified heavy-job queue model normalized at decode (host-load.ts), interactive Rail AnchoredOverlay host popover shared with Phone BottomSheet, subtle state dots replacing RailUndeclared/RailLeftovers.
// 4. Desktop HomeScreen de-duplication when listOn === true (kept when list hidden and on Phone Status).
// The components are rendered (test/dom.ts); what a render cannot show is found by symbol or selector (test/source.ts).

import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { act } from "preact/test-utils";
import { SECTIONS, bulkSettle, finishedToSettle, isUnread, sectionOf, sections } from "../src/features/inbox/inbox-order.ts";
import { normalizeLoad, syncQueueFromSlots, type HostLoad } from "../src/features/hosts/host-load.ts";
import { entryText, hostQueue, threadEntry } from "../src/features/hosts/heavy-queue.ts";
import { slotQueue } from "../src/features/inbox/slot-queue.ts";
import { columns } from "../src/features/changes/board.ts";
import { catchUp } from "../src/features/inbox/catch-up.ts";
import { invariantRows } from "../src/features/hosts/invariants.ts";
import { changeChip } from "../src/features/thread/offers.ts";
import { decodeSectionOpen } from "../src/features/inbox/selection.ts";
import { keyHints } from "../src/app/keys.ts";
import { thread, TH } from "./helpers.ts";
import { cssFor, declaration, sourceFiles } from "./source.ts";
import { mount, withMount } from "./dom.ts";
import { ApiContext } from "../src/api/api-context.ts";
import type { Api } from "../src/api/contract.ts";
import { InboxSections } from "../src/features/inbox/inbox-sections.tsx";
import { CatchUpBlock, JumpBar } from "../src/features/thread/conversation-ui.tsx";
import { HomeScreen } from "../src/features/inbox/home-ui.tsx";
import { LoadRail, LoadSheetBody } from "../src/features/hosts/load-ui.tsx";
import type { Thread } from "../src/state/types/thread.ts";

/** The source files that declare a function, class or const named `name`, as a component is (none for one that is gone). */
const declared = (name: string) => sourceFiles(/\.tsx?$/).filter((f) => new RegExp(`\\b(?:function|const|class)\\s+${name}\\b`).test(f.code)).map((f) => f.path);
/** The source files that use the identifier `name` at all. */
const used = (name: string) => sourceFiles(/\.tsx?$/).filter((f) => new RegExp(`\\b${name}\\b`).test(f.code)).map((f) => f.path);
/** A fake Api with only what the rendered parts read: the load (`hosts`) and the quotas. */
const fakeApi = (hosts: HostLoad[] = []) => ({ load: () => Promise.resolve(hosts), quota: () => Promise.resolve([]) }) as unknown as Api;
/** Lets the fake Api's answers land (every pending promise settles before a timer runs) and renders what they changed. */
const settle = () => act(() => new Promise<void>((r) => setTimeout(r, 0)));

test("Pillar 3.1: the linear sections match g1–g6 and no section closes by itself on a timer", () => {
  assert.deepEqual(
    SECTIONS.map((s) => [s.g, s.key, s.label]),
    [
      [1, "needs", "Your move"],
      [2, "stopped", "Stopped"],
      [3, "seen", "Finished"],
      [4, "working", "Moving without you"],
      [5, "snoozed", "Snoozed"],
      [6, "settled", "Settled"],
    ],
  );
  for (const gone of ["AUTO_HIDE_MS", "AUTO_HIDE_SECTIONS", "hideStep", "hideClocks"]) assert.deepEqual(used(gone), [], `${gone}: Snoozed and Settled no longer close after 10 s`);
  assert.deepEqual(decodeSectionOpen({ snoozed: true, settled: true, seen: false }), { snoozed: true, settled: true, seen: false });
  const hints = keyHints({ dialog: null, zone: "list", hasSelection: false, picked: 0, view: null, card: null, cardMulti: false, running: false, failed: false, undo: false, inText: false });
  assert.ok(hints.some(([k]) => k === "g1–6"));
});

test("Pillar 3.1: Finished sorts unread first by arrival then seen by seenAt, and Settle all excludes unread rows on sweep", () => {
  const u1 = thread("u1", "done", "seen", { activityAt: "2026-12-17T09:00:00Z" });
  const u2 = thread("u2", "done", "seen", { activityAt: "2026-12-17T10:00:00Z" });
  const s1 = thread("s1", "seen", "seen", { view: { seenAt: "2026-12-17T08:00:00Z" } });
  const s2 = thread("s2", "seen", "seen", { view: { seenAt: "2026-12-17T11:00:00Z" } });
  const p = thread("p", "seen", "seen", { pinnedAt: "2026-12-17T07:00:00Z" });

  assert.equal(sectionOf(u1), "seen");
  assert.equal(isUnread(u1), true);
  assert.equal(isUnread(s1), false);

  const sec = sections({ s1, s2, u2, u1, p });
  assert.deepEqual(
    sec.seen.map((t) => t.id),
    ["u1", "u2", "s2", "s1", "p"],
    "unread sorted first (oldest arrival first), then seen (newest seenAt first)",
  );

  const fin = finishedToSettle(sec.seen);
  assert.equal(fin.any, true);
  const swept = bulkSettle(
    fin.ids.map((id) => ({ s1, s2, u2, u1, p }[id]!)),
    true,
  );
  assert.deepEqual(swept, { ids: ["s2", "s1"], kept: 1, unread: 2, running: 0, held: 0, stopped: 0 });
});

test("Pillar 3.1: ThreadRow unifies NeedsRowBody and OneRowBody with uniform Pinned density", () => {
  assert.equal(declaration("ThreadRow").path.endsWith(".tsx"), true, "one ThreadRow draws every row");
  assert.deepEqual(declared("NeedsRowBody"), []);
  assert.deepEqual(declared("OneRowBody"), []);
  const p = thread("p", "seen", "seen", { pinnedAt: "2026-12-17T07:00:00Z" });
  const w = thread("w", "working", "working");
  const sec = sections({ p, w });
  assert.deepEqual(sec.pinned.map((t) => t.id), ["p"]);
  for (const phone of [false, true]) {
    const drawn: [string, string][] = [];
    const renderRow = (t: Thread, ctx: { density: string }) => {
      drawn.push([t.id, ctx.density]);
      return h("div", { "data-id": t.id }, t.id);
    };
    const props = { sec, yours: 0, rows: sec, guest: null, now: Date.now(), open: { working: true }, expanded: {}, onToggle() {}, onExpand() {}, onOpenThread() {}, renderRow };
    withMount(
      h(ApiContext.Provider, { value: fakeApi() }, h(InboxSections, props)),
      () => {
        assert.deepEqual(
          drawn.filter(([id]) => id === "p").map(([, d]) => d),
          ["compact"],
          `${phone ? "phone" : "desktop"}: a pinned row is drawn compact`,
        );
      },
      { front: phone ? "phone" : "desktop" },
    );
  }
  assert.ok(
    cssFor(".one.dn .t").some((r) => /font-weight:\s*600/.test(r.body)),
    "a compact row's title keeps the weight of the others",
  );
});

test("Pillar 3.2: single Your move vocabulary across Board, Catch-up, JumpBar, Invariants, and chips", () => {
  const boardCols = columns([], false);
  assert.equal(boardCols[0].key, "needs");
  assert.equal(boardCols[0].label, "Your move");

  const cu = catchUp({
    since: 100,
    items: [{ kind: "assistant", key: "m1", text: "Done", at: 200 }],
    attention: { state: "asking", section: "needs", reason: "" },
    changes: [],
    docked: true,
    waitingCard: false,
  });
  assert.equal(cu?.asks, "Your move");

  withMount(h(JumpBar, { can: { prev: false, next: false, own: false, needs: 2 }, fresh: 0, onJump() {}, onEnd() {} }), (m) => {
    assert.equal(m.one(".cv-jn").text, "Your move · 2", "the jump bar's next card");
    assert.doesNotMatch(m.text(), /Needs you/);
  });
  withMount(h(CatchUpBlock, { cu: cu!, since: 100, now: 200, onFrom() {}, onCard() {}, onClose() {} }), (m) => {
    assert.equal(m.one(".cu-ask .cu-k").text, "Your move", "the catch-up's ask");
    assert.doesNotMatch(m.text(), /Needs you/);
  });

  const invHost: HostLoad = {
    host: "host-a",
    cores: 8,
    load: [1, 1, 1],
    cgroups: true,
    threads: [],
    invariants: {
      cards: [{ id: "inv1", text: "Broken", evidence: "x", at: "2026-12-17T10:00:00Z" }],
      stats: [{ id: "inv1", text: "Broken", count: 1, last: "2026-12-17T10:00:00Z" }],
    },
  };
  assert.match(invariantRows(invHost, Date.parse("2026-12-17T10:05:00Z"))[0].desc, /in Your move$/);

  const chip = changeChip({
    pr: null,
    changes: [
      {
        id: "c1",
        key: "k1",
        kind: "code",
        title: "Deploy",
        phase: "working",
        phaseBy: "agent",
        createdAt: "2026-12-17T09:00:00Z",
        updatedAt: "2026-12-17T09:00:00Z",
        need: { cause: "ready", text: "Ready" },
      } as never,
    ],
  });
  assert.ok(chip?.text.includes("your move"));
});

test("Pillar 3.3: normalizeLoad synthesizes unified h.queue from legacy h.slots and syncs optimistic reorders", () => {
  const legacy: HostLoad = {
    host: "host-a",
    cores: 8,
    load: [2, 1, 1],
    cgroups: true,
    threads: [
      { id: "t_run", memory: 2e9, job: "yarn build" },
      { id: "t_pause", memory: 1e9, job: "make test", paused: true },
    ],
    slots: {
      n: 2,
      why: "needs ≈ 30 % CPU, 5 % free",
      held: [
        { owner: "t_run", kind: "build", pct: 45 },
        { owner: "t_pause", kind: "test", pct: 30 },
      ],
      waiting: [
        { owner: "t_w1", kind: "test", pct: 30 },
        { owner: "t_w2", kind: "e2e", pct: 25 },
      ],
    },
  };

  const [norm] = normalizeLoad([legacy]);
  assert.ok(Array.isArray(norm.queue), "legacy slots synthesized into h.queue");
  const q = hostQueue(norm);
  assert.deepEqual(
    q.map((e) => [e.thread, e.state, e.place ?? null]),
    [
      ["t_w1", "queued", 1],
      ["t_w2", "queued", 2],
      ["t_run", "running", null],
      ["t_pause", "paused", null],
    ],
  );
  assert.equal(entryText(threadEntry([norm], "t_run")!.entry, Date.now()), "Running · yarn build · 2.0 GB");
  assert.equal(entryText(threadEntry([norm], "t_pause")!.entry, Date.now()), "Paused: memory · make test");
  assert.equal(entryText(threadEntry([norm], "t_w1")!.entry, Date.now()), "Queued 1st · test job");
  assert.equal(threadEntry([norm], "t_w1")!.entry.why, "needs ≈ 30 % CPU, 5 % free");

  // Optimistic reorder via syncQueueFromSlots updates h.queue order and places.
  const reordered = syncQueueFromSlots(norm, { ...norm.slots!, waiting: [norm.slots!.waiting[1], norm.slots!.waiting[0]] });
  assert.deepEqual(
    hostQueue(reordered)
      .filter((e) => e.state === "queued")
      .map((e) => [e.thread, e.place]),
    [
      ["t_w2", 1],
      ["t_w1", 2],
    ],
  );

  // Queue-only hosts (without legacy slots) still produce QueueEntry via slotQueue.
  const modernOnly: HostLoad = {
    host: "host-b",
    cores: 8,
    load: [1, 1, 1],
    cgroups: true,
    threads: [],
    queue: [{ thread: "t_q1", state: "queued", class: "make test", place: 1, since: "2026-12-17T10:00:00Z" }],
  };
  assert.deepEqual(slotQueue([modernOnly]), [{ host: "host-b", owner: "t_q1", kind: "make test", pos: 1, priority: false }]);

  // Row status renderer has no legacy ThreadJob / ThreadSlotText fallback chain.
  assert.ok(declaration("RowHeavyStatus"), "a row's heavy-job status has one renderer");
  for (const gone of ["ThreadJob", "ThreadSlotText"]) assert.deepEqual(used(gone), [], gone);
});

test("Pillar 3.3: the Rail's host card opens on a click as a popover, without RailUndeclared/RailLeftovers, and holds the phone sheet's body", async () => {
  for (const gone of ["RailUndeclared", "RailLeftovers"]) assert.deepEqual(declared(gone), [], `${gone} as a component`);
  const now = Date.now();
  const host: HostLoad = {
    host: "host-a",
    hostId: TH,
    cores: 8,
    load: [1, 1, 1],
    cgroups: true,
    threads: [],
    slots: { n: 2, held: [], waiting: [], why: "", undeclared: [{ thread: "t_map", cpu: 2, mem: 2e9, cpuPct: 50, memPct: 20, since: new Date(now - 180_000).toISOString(), command: "node e2e.mjs", paused: false, queued: false, overCpu: true, overMem: false }] },
    leftovers: [{ id: "11@1", thread: "t_map", pid: 11, name: "chromium", command: "chromium --headless", procs: 1, rss: 1e9, started: new Date(now - 600_000).toISOString(), seen: new Date(now - 60_000).toISOString() }],
  };
  const sectionsOf = (root: { all(sel: string): { getAttribute(k: string): string | null }[] }) => root.all("section.hpsec").map((s) => s.getAttribute("aria-label"));
  const m = mount(h(ApiContext.Provider, { value: fakeApi([host]) }, h(LoadRail, null)));
  try {
    await settle();
    const meter = m.one(".rldr");
    // the fake document has no layout: the meter gets the box it has on a real rail, so the popover has an anchor
    meter.getBoundingClientRect = () => ({ x: 8, y: 300, left: 8, top: 300, right: 64, bottom: 340, width: 56, height: 40, toJSON: () => ({}) });
    assert.equal(meter.getAttribute("aria-haspopup"), "dialog");
    m.fire(meter, "mouseenter");
    assert.equal(m.find(".hpop"), null, "hovering the meter opens nothing");
    m.fire(meter, "click");
    assert.equal(m.one(".rldr").getAttribute("aria-expanded"), "true");
    const pop = m.one(".hpop");
    assert.ok(pop.querySelector('.mls[data-host="host-a"]'), "the popover shows the host's body");
    const inPop = sectionsOf({ all: (sel) => pop.querySelectorAll(sel) });
    assert.deepEqual(inPop, ["Undeclared heavy work", "Leftover processes"], "undeclared work and leftovers are in the popover");
  } finally {
    m.unmount();
  }
  withMount(h(ApiContext.Provider, { value: fakeApi() }, h(LoadSheetBody, { hosts: [{ name: "host-a", load: host }] })), (s) => {
    assert.ok(s.find('.mls[data-host="host-a"]'), "the phone's sheet shows the same body");
    assert.deepEqual(sectionsOf(s), ["Undeclared heavy work", "Leftover processes"]);
  });
});

test("Pillar 3.4: the desktop Status drops the next-decision list and the meters while the inbox list is open; the phone keeps them", async () => {
  const t1 = thread("t1", "asking", "needs", { attention: { state: "asking", section: "needs", reason: "", group: "answer" } });
  const sec = sections({ t1 });
  const home = (o: { listOn?: boolean }) =>
    h(ApiContext.Provider, { value: fakeApi() }, h(HomeScreen, { sec, needs: [t1], projects: [], profiles: {}, hosts: [{ name: "h1", online: true, id: TH }], now: Date.now(), loaded: true, conn: "live", onOpen() {}, onAllNeeds() {}, onRound() {}, keys: [["n", "New"]] as [string, string][], ...o }));
  const look = async (o: { phone?: boolean; listOn?: boolean }) => {
    const m = mount(home({ listOn: o.listOn }), { front: o.phone ? "phone" : "desktop" });
    try {
      await settle();
      return { next: !!m.find(".st-next"), meters: m.find("footer.st-sys")?.getAttribute("aria-label") ?? null, text: m.text() };
    } finally {
      m.unmount();
    }
  };
  const open = await look({ listOn: true });
  assert.equal(open.next, false, "desktop with the list open: no next-decision list");
  assert.match(open.text, /1 in Your move/);
  assert.equal(open.meters, "Host info and keys", "desktop with the list open: no meters or quotas");
  const hidden = await look({ listOn: false });
  assert.equal(hidden.next, true, "desktop with the list hidden: the next decision");
  assert.notEqual(hidden.meters, "Host info and keys");
  const phone = await look({ phone: true, listOn: true });
  assert.equal(phone.next, true, "the phone's Status keeps the next decision");
  assert.match(declaration("DesktopApp").code, /<HomeScreen\b[^>]*listOn=\{listOn\}/, "the desktop shell tells Status whether the list is open");
});
