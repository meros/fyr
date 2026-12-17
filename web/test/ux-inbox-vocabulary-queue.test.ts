// Decision 0049 Wave B, Pillar 3 (V0.ux-inbox-vocabulary-queue):
// 1. Five linear inbox sections (g1–g5), Finished merges unread + seen with Settle all sweep safety, no 10 s auto-hide, unified ThreadRow.
// 2. Single "Your move" vocabulary across Inbox, Home/Status, Changes board, Catch-up, JumpBar, Invariants, and chips.
// 3. Unified heavy-job queue model normalized at decode (host-load.ts), interactive Rail AnchoredOverlay host popover shared with Phone BottomSheet, subtle state dots replacing RailUndeclared/RailLeftovers.
// 4. Desktop HomeScreen de-duplication when listOn === true (kept when list hidden and on Phone Status).

import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { SECTIONS, bulkSettle, finishedToSettle, isUnread, sectionOf, sections } from "../src/store.ts";
import { normalizeLoad, syncQueueFromSlots, type HostLoad } from "../src/host-load.ts";
import { entryText, hostQueue, threadEntry } from "../src/heavy-queue.ts";
import { slotQueue } from "../src/slot-queue.ts";
import { columns } from "../src/board.ts";
import { catchUp } from "../src/catch-up.ts";
import { invariantRows } from "../src/invariants.ts";
import { changeChip } from "../src/offers.ts";
import { decodeSectionOpen } from "../src/selection.ts";
import { keyHints } from "../src/keys.ts";
import { thread } from "./helpers.ts";

const srcDir = new URL("../src/", import.meta.url).pathname;
const read = (f: string) => readFileSync(join(srcDir, f), "utf8");

test("Pillar 3.1: five linear sections match g1–g5 and auto-hide module is removed", () => {
  assert.deepEqual(
    SECTIONS.map((s) => [s.g, s.key, s.label]),
    [
      [1, "needs", "Your move"],
      [2, "seen", "Finished"],
      [3, "working", "Moving without you"],
      [4, "snoozed", "Snoozed"],
      [5, "settled", "Settled"],
    ],
  );
  assert.equal(existsSync(join(srcDir, "inbox-autohide.ts")), false, "inbox-autohide.ts is deleted");
  assert.deepEqual(decodeSectionOpen({ snoozed: true, settled: true, seen: false }), { snoozed: true, settled: true, seen: false });
  const hints = keyHints({ dialog: null, zone: "list", hasSelection: false, picked: 0, view: null, card: null, cardMulti: false, running: false, failed: false, undo: false, inText: false });
  assert.ok(hints.some(([k]) => k === "g1–5"));
  assert.ok(!hints.some(([k]) => k === "g1–6"));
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
  assert.deepEqual(swept, { ids: ["s2", "s1"], kept: 1, unread: 2, running: 0 });
});

test("Pillar 3.1: ThreadRow unifies NeedsRowBody and OneRowBody with uniform Pinned density", () => {
  const rowUi = read("row-ui.tsx");
  assert.match(rowUi, /export function ThreadRow\b/);
  assert.doesNotMatch(rowUi, /export function NeedsRowBody\b/);
  assert.doesNotMatch(rowUi, /export function OneRowBody\b/);
  assert.match(read("inbox-sections.tsx"), /p\.rows\.pinned\.map\(\(t\) => p\.renderRow\(t, \{ density: "compact" \}\)\)/);
  assert.match(read("rail-inbox.css"), /\.one\.dn \.t\{font-weight:600\}/);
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

  const convUi = read("conversation-ui.tsx");
  assert.match(convUi, /Your move\{can\.needs > 1/);
  assert.match(convUi, /<span class="cu-k">Your move<\/span>/);
  assert.doesNotMatch(convUi, />Needs you/);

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
  const rowUi = read("row-ui.tsx");
  assert.match(rowUi, /function RowHeavyStatus\b/);
  assert.doesNotMatch(rowUi, /ThreadJob|ThreadSlotText/);
});

test("Pillar 3.3 & 3.4: Rail uses AnchoredOverlay popover without RailUndeclared/RailLeftovers, and Desktop HomeScreen de-duplicates when listOn", () => {
  const loadUi = read("load-ui.tsx");
  assert.match(loadUi, /<AnchoredOverlay\b/);
  assert.doesNotMatch(loadUi, /function RailUndeclared\b|function RailLeftovers\b|HoverCard/);
  assert.match(loadUi, /function HostLoadBody\b/);
  assert.match(loadUi, /function HostLeftoversSection\b/);
  assert.match(loadUi, /function HostUndeclaredSection\b/);

  const homeUi = read("home-ui.tsx");
  assert.match(homeUi, /const dedup = !p\.phone && !!p\.listOn;/);
  assert.match(homeUi, /mode === "next" && !dedup && <NextDecision/);
  assert.match(homeUi, /hideMeters=\{dedup\}/);
  assert.match(read("app.tsx"), /<HomeScreen\b[^>]*listOn=\{listOn\}/);
});
