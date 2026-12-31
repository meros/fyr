// V0.calm-5x: slim rail, Your move + Workspaces + unread Finished defaults, abnormal-only telemetry with full details
// inside Details, and 1-primary thread header + short ⋯ menu with More… disclosure.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { COLLAPSED_BY_DEFAULT, isOpen, isUnreadPeek, sections } from "../src/features/inbox/inbox-order.ts";
import { cutSection } from "../src/features/inbox/selection.ts";
import { inboxSectionView } from "../src/features/inbox/inbox-sections.ts";
import { hostRailNews, threadUse, type HostLoad } from "../src/features/hosts/host-load.ts";
import { LoadRail } from "../src/features/hosts/load-ui.tsx";
import { isThreadLoadAbnormal } from "../src/features/thread/thread-load.ts";
import { deskHeaderButtons, deskThreadMenu, threadActions } from "../src/features/thread/actions.ts";
import { entryForKey, flatMenuItems, menuEntries } from "../src/ui/menu.ts";
import { ApiContext } from "../src/api/api-context.ts";
import { fakeApi } from "./phone-props.ts";
import { mount, withMount } from "./dom.ts";
import { needsThread, thread } from "./helpers.ts";

const calmHost = (name = "host-a"): HostLoad => ({
  host: name,
  cores: 8,
  load: [1.2, 1.0, 0.9],
  cgroups: true,
  threads: [{ id: "t_calm", cpu: 0.3, memory: 380e6 }],
  slots: { n: 2, held: [], waiting: [], cpuPct: 10, memPct: 15, usedPct: 15 },
});

test("V0.calm-5x: inbox defaults keep Your move + Workspaces open and peek unread Finished rows above the fold", () => {
  assert.deepEqual(COLLAPSED_BY_DEFAULT, ["stopped", "seen", "working", "snoozed", "settled"]);
  assert.equal(isOpen("needs", {}), true);
  assert.equal(isOpen("workspaces", {}), true);
  assert.equal(isOpen("working", {}), false);
  assert.equal(isOpen("seen", {}), false);
  assert.equal(isOpen("stopped", {}), false);

  const u = thread("t_u", "done", "seen");
  const s1 = thread("t_s1", "seen", "seen");
  const s2 = thread("t_s2", "seen", "seen");
  assert.equal(isUnreadPeek(u, {}), true);
  assert.equal(isUnreadPeek(s1, {}), false);
  assert.equal(isUnreadPeek(u, { seen: false }), false);

  const sec = sections({ t_u: u, t_s1: s1, t_s2: s2 });
  const peek = inboxSectionView({ key: "seen", sec, rows: sec, open: {}, expanded: {}, guest: null, queue: [], ordering: false, now: Date.now(), phone: false });
  assert.equal(peek.peekingUnread, true);
  assert.equal(peek.hiddenSeen, 2);
  assert.deepEqual(peek.shown.map((t) => t.id), ["t_u"]);

  // Once Finished is explicitly opened, all seen rows appear with no hiddenSeen fold.
  const full = inboxSectionView({ key: "seen", sec, rows: sec, open: { seen: true }, expanded: {}, guest: null, queue: [], ordering: false, now: Date.now(), phone: false });
  assert.equal(full.peekingUnread, false);
  assert.equal(full.hiddenSeen, 0);
  assert.deepEqual(full.shown.map((t) => t.id), ["t_u", "t_s1", "t_s2"]);

  // With only seen rows and no unread, Finished starts completely collapsed.
  const seenOnly = sections({ t_s1: s1, t_s2: s2 });
  const folded = inboxSectionView({ key: "seen", sec: seenOnly, rows: seenOnly, open: {}, expanded: {}, guest: null, queue: [], ordering: false, now: Date.now(), phone: false });
  assert.equal(folded.peekingUnread, false);
  assert.equal(folded.shown.length, 0);

  // cutSection ignores folded/peeking sections so opening a read thread in Finished never loops expansion.
  assert.equal(cutSection(sec, "t_s1", { seen: 1 }, {}), null);
  assert.equal(cutSection(sec, "t_s1", { seen: 1 }, { seen: true }), "seen");
});

test("V0.calm-5x: host load and thread telemetry stay hidden while calm and surface only when abnormal", async () => {
  const calm = calmHost();
  assert.equal(hostRailNews(calm), false);
  assert.equal(hostRailNews({ ...calm, load: [10, 9, 8] }), true, "high load surfaces");
  assert.equal(hostRailNews({ ...calm, slots: { ...calm.slots!, waiting: [{ owner: "t1", kind: "test" }] } }), true, "queued job surfaces");
  assert.equal(hostRailNews({ ...calm, leftovers: [{ id: "l1", pid: 1, command: "node", memory: 1e8, since: "2026-01-01T00:00:00Z" }] as never }), true, "leftover surfaces");

  // LoadRail renders nothing when all hosts are calm.
  const api = fakeApi([], { load: async () => [calm] });
  const m = mount(h(ApiContext.Provider, { value: api }, h(LoadRail, null)));
  try {
    await new Promise((r) => setImmediate(r));
    assert.equal(m.all("button.rldr").length, 0, "calm host stays off the desktop rail");
  } finally {
    m.unmount();
  }

  // Thread load abnormality and row use chip hot threshold.
  assert.equal(isThreadLoadAbnormal({ id: "t", cpu: 0.4, memory: 380e6 }), false);
  assert.equal(isThreadLoadAbnormal({ id: "t", cpu: 2.5, memory: 380e6 }), true, "hot CPU");
  assert.equal(isThreadLoadAbnormal({ id: "t", cpu: 0.1, memory: 5e9 }), true, "high memory");
  assert.equal(isThreadLoadAbnormal({ id: "t", cpu: 0.1, memory: 300e6, paused: true }), true, "paused by guard");
  assert.equal(threadUse([calm], "t_calm")?.level, "calm");
  assert.equal(threadUse([{ ...calm, threads: [{ id: "t_big", cpu: 0.1, memory: 4.5e9 }] }], "t_big")?.level, "hot");
});

test("V0.calm-5x: desktop thread header shows at most one primary button and folds rare actions under More…", () => {
  const active = thread("t1", "seen", "seen");
  const failed = needsThread("t2", "failed", "unblock");
  const settled = thread("t3", "settled", "settled", { settledAt: "2026-01-01T00:00:00Z" });

  assert.deepEqual(deskHeaderButtons(active), ["settle"]);
  assert.deepEqual(deskHeaderButtons(failed), ["retry"]);
  assert.deepEqual(deskHeaderButtons(settled), []);

  // Pin and Snooze are in ⋯ (primary), while rare actions fold under More….
  const entries = menuEntries(deskThreadMenu(active));
  const topIds = entries.flatMap((e) => ("sep" in e || "more" in e ? [] : [e.id]));
  assert.ok(topIds.includes("pin") && topIds.includes("snooze") && topIds.includes("project") && topIds.includes("handover"));
  assert.ok(!topIds.includes("regenTitle") && !topIds.includes("liveView") && !topIds.includes("archive"));
  assert.ok(entries.some((e) => "more" in e), "rare actions fold under More…");
  assert.ok(flatMenuItems(entries).some((x) => x.id === "regenTitle"));
  assert.equal(entryForKey(entries, "#")?.id, "archive", "folded shortcut keys still work in open menus");

  // Armed "Cancel settle when done" stays primary so it can be cancelled directly.
  const armed = thread("t4", "working", "working", { running: true, settleWhenDone: true });
  const armedActs = threadActions(armed, "thread");
  assert.equal(armedActs.find((a) => a.id === "settleWhenDone")?.secondary, undefined);
});

// Keep withMount imported for sanity check on empty LoadRail render without warnings.
test("V0.calm-5x: empty LoadRail mounts cleanly", () => {
  withMount(h(ApiContext.Provider, { value: fakeApi([]) }, h(LoadRail, null)), (m) => {
    assert.equal(m.all("button.rldr").length, 0);
  });
});
