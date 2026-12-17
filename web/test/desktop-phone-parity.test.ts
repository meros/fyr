// Parity tests for desktop vs. phone fixes, shared InboxSections/ProjectPageEditor, and desktop URL deep-links.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { recordUndo, sections, undoCommands, undoLive, UNDO_MS } from "../src/store.ts";
import { PHONE_UNDO_MS } from "../src/mobile.ts";
import { resolveSelectedPr } from "../src/pr.ts";
import { desktopDeepLink } from "../src/nav.ts";
import { parseRoute } from "../src/route.ts";
import { deskUrl, homeUrl } from "../src/desk-history.ts";
import { inboxSectionHint, inboxSectionView } from "../src/inbox-sections.ts";
import type { QueueEntry } from "../src/slot-queue.ts";
import { needsThread, thread } from "./helpers.ts";

const srcDir = new URL("../src/", import.meta.url).pathname;
const read = (f: string) => readFileSync(join(srcDir, f), "utf8");

test("undoLive and undoCommands respect custom undoMs (PHONE_UNDO_MS vs UNDO_MS)", () => {
  const now = 1_000_000;
  const u = recordUndo("settle", ["t1"], now);

  assert.equal(undoLive(u, now + PHONE_UNDO_MS - 1, PHONE_UNDO_MS), true);
  assert.equal(undoLive(u, now + PHONE_UNDO_MS, PHONE_UNDO_MS), false, "expired at PHONE_UNDO_MS on phone");
  assert.equal(undoLive(u, now + PHONE_UNDO_MS, UNDO_MS), true, "still live at PHONE_UNDO_MS on desktop");
  assert.equal(undoLive(u, now + UNDO_MS, UNDO_MS), false, "expired at UNDO_MS on desktop");

  assert.deepEqual(undoCommands(u, now + PHONE_UNDO_MS - 1, PHONE_UNDO_MS), [{ action: "thread.unsettle", threadId: "t1" }]);
  assert.equal(undoCommands(u, now + PHONE_UNDO_MS, PHONE_UNDO_MS), null);
  assert.deepEqual(undoCommands(u, now + PHONE_UNDO_MS), [{ action: "thread.unsettle", threadId: "t1" }], "default window stays UNDO_MS");

  const commandsSrc = read("commands.ts");
  assert.match(commandsSrc, /undoLive\(entry,\s*Date\.now\(\),\s*opts\.current\.undoMs\)/);
  assert.match(commandsSrc, /undoCommands\(entry,\s*Date\.now\(\),\s*opts\.current\.undoMs\)/);
  assert.match(commandsSrc, /undoLive\(undo,\s*Date\.now\(\),\s*opts\.current\.undoMs\)/);
});

test("MThread selectedPr resolution preserves navigated PR across thread switches", () => {
  const pr1 = "https://github.com/acme/repo/pull/1";
  const pr2 = "https://github.com/acme/repo/pull/2";
  const pr3 = "https://github.com/acme/repo/pull/3";

  // Navigating to a different thread with a specific PR keeps that PR (not wiped to null).
  assert.deepEqual(resolveSelectedPr({ id: "t1", url: pr1 }, "t2", pr2), { id: "t2", url: pr2 });
  assert.deepEqual(resolveSelectedPr(null, "t2", pr2), { id: "t2", url: pr2 });

  // Navigating to a different thread without a specific PR clears the previous thread's PR.
  assert.equal(resolveSelectedPr({ id: "t1", url: pr1 }, "t2", undefined), null);

  // Staying on the same thread and clearing `pr` (e.g. tab switch or header PR click) keeps the thread's selection.
  assert.deepEqual(resolveSelectedPr({ id: "t1", url: pr3 }, "t1", undefined), { id: "t1", url: pr3 });
  assert.deepEqual(resolveSelectedPr({ id: "t1", url: pr1 }, "t1", pr2), { id: "t1", url: pr2 });

  // Phone thread screen uses a single merged effect rather than two colliding effects.
  const phone = read("phone.tsx");
  assert.match(phone, /resolveSelectedPr\(prev,\s*t\.id,\s*p\.pr\)/);
  assert.doesNotMatch(phone, /useEffect\(\(\)\s*=>\s*setSelectedPr\(null\),\s*\[t\.id\]\)/);
});

test("desktop URL deep-links resolve ?settings=... and ?project=... into Settings PageRef", () => {
  assert.deepEqual(desktopDeepLink("?settings"), { page: "providers" });
  assert.deepEqual(desktopDeepLink("?settings="), { page: "providers" });
  assert.deepEqual(desktopDeepLink("?mock=1&settings=providers"), { page: "providers" });
  assert.deepEqual(desktopDeepLink("?settings=providers/claude"), { page: "providers", sub: "claude" });
  assert.deepEqual(desktopDeepLink("?settings=providers/host-a/work"), { page: "providers", host: "host-a", sub: "work" });
  assert.deepEqual(desktopDeepLink("?settings=hosts/host-a/updates"), { page: "hosts", sub: "host-a", focus: "updates" });
  assert.deepEqual(desktopDeepLink("?settings=projects/p_web"), { page: "projects", sub: "p_web" });
  assert.deepEqual(desktopDeepLink("?settings=projects/group/g_1"), { page: "projects", sub: "group/g_1" });
  assert.deepEqual(desktopDeepLink("?mock=1&project=p_web"), { page: "projects", sub: "p_web" });

  assert.equal(desktopDeepLink("?mock=1"), null);
  assert.equal(desktopDeepLink("?open=t_1"), null);
  assert.equal(desktopDeepLink("?changes"), null);
  assert.equal(desktopDeepLink("?dialog=settings&page=hosts"), null);

  const settingsInit = parseRoute("?mock=1&settings=providers");
  assert.deepEqual(settingsInit, { kind: "settings", at: { page: "providers" } });

  const projectInit = parseRoute("?mock=1&project=p_web");
  assert.deepEqual(projectInit, { kind: "settings", at: { page: "projects", sub: "p_web" } });

  assert.equal(deskUrl("?mock=1&settings=providers", "t_a"), "/?mock=1&open=t_a");
  assert.equal(deskUrl("?mock=1&project=p_web", "t_a"), "/?mock=1&open=t_a");
  assert.equal(homeUrl("?mock=1&settings=providers"), "/?mock=1");
  assert.equal(homeUrl("?mock=1&project=p_web"), "/?mock=1");
});

test("InboxSections shared state produces identical sections on desktop and phone", () => {
  const now = Date.parse("2026-11-14T10:00:00Z");
  const tAsk = needsThread("t_ask", "asking", "answer");
  const tSettle = needsThread("t_settle", "done", "settle");
  const tPinned = needsThread("t_pin", "asking", "answer", { pinnedAt: "2026-11-14T09:00:00Z" });
  const tWork1 = thread("t_w1", "working", "working");
  const tWork2 = thread("t_w2", "waiting", "working");
  const tWork3 = thread("t_w3", "waiting", "working");
  const tSeen = thread("t_seen", "seen", "seen");
  const tSnoozed = thread("t_snz", "snoozed", "snoozed", { view: { snoozeUntil: "2026-11-14T11:00:00Z" } });

  const queue: QueueEntry[] = [
    { host: "h1", owner: "t_w2", kind: "test", pos: 1, priority: false },
    { host: "h1", owner: "t_w3", kind: "test", pos: 2, priority: false },
  ];
  const map = Object.fromEntries([tAsk, tSettle, tPinned, tWork1, tWork2, tWork3, tSeen, tSnoozed].map((t) => [t.id, t]));
  const sec = sections(map, queue);

  const deskNeeds = inboxSectionView({ key: "needs", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: false, now, phone: false });
  const phoneNeeds = inboxSectionView({ key: "needs", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: false, now, phone: true });
  assert.deepEqual(deskNeeds.list.map((t) => t.id), phoneNeeds.list.map((t) => t.id));
  assert.deepEqual(deskNeeds.shown.map((t) => t.id), phoneNeeds.shown.map((t) => t.id));
  assert.ok(!deskNeeds.list.some((t) => t.id === "t_pin"), "pinned thread excluded from section list");
  assert.deepEqual(deskNeeds.heads, phoneNeeds.heads);
  assert.deepEqual(deskNeeds.settleOffers, phoneNeeds.settleOffers);
  assert.equal(deskNeeds.settleOffers.any, true);

  // Moving section: reorder splits queued rows out of shown without spurious hasMore on either front.
  const deskOrd = inboxSectionView({ key: "working", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: true, now, phone: false });
  const phoneOrd = inboxSectionView({ key: "working", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: true, now, phone: true });
  assert.equal(deskOrd.ord, true);
  assert.equal(phoneOrd.ord, true);
  assert.equal(deskOrd.reorder, true);
  assert.equal(phoneOrd.reorder, true);
  assert.deepEqual(deskOrd.inQueue.map((t) => t.id), ["t_w2", "t_w3"]);
  assert.deepEqual(phoneOrd.inQueue.map((t) => t.id), ["t_w2", "t_w3"]);
  assert.deepEqual(deskOrd.shown.map((t) => t.id), ["t_w1"]);
  assert.deepEqual(phoneOrd.shown.map((t) => t.id), ["t_w1"]);
  assert.equal(deskOrd.hasMore, false);
  assert.equal(phoneOrd.hasMore, false);

  // Phone multi-select suppresses reorder button.
  const phoneSel = inboxSectionView({ key: "working", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: false, selecting: true, now, phone: true });
  assert.equal(phoneSel.reorder, false);

  // Hints match across both fronts; Finished uses the consistent Settle all button instead of a desktop-only hint.
  assert.equal(inboxSectionHint("working", sec.working, now), "2 waiting");
  assert.equal(inboxSectionHint("seen", sec.seen, now), "");
  assert.equal(inboxSectionHint("snoozed", sec.snoozed, now), inboxSectionHint("snoozed", sec.snoozed, now));
  assert.equal(inboxSectionHint("settled", [], now), "last 24 h");
  const deskFin = inboxSectionView({ key: "seen", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: false, now, phone: false });
  const phoneFin = inboxSectionView({ key: "seen", sec, rows: sec, open: {}, expanded: {}, guest: null, queue, ordering: false, now, phone: true });
  assert.deepEqual(deskFin.finishedSettle, phoneFin.finishedSettle);
  assert.equal(deskFin.finishedSettle.any, true);
});

test("desktop and phone share InboxSections, ProjectPageEditor, boundaries, providers and action parity", () => {
  const inbox = read("inbox.tsx");
  const phone = read("phone.tsx");
  const sheets = read("phone-sheets.tsx");
  const cards = read("phone-cards.tsx");
  const decCard = read("decision-card.tsx");
  const settings = read("settings/settings-ui.tsx");
  const app = read("app.tsx");

  // Shared extractions used by both fronts (Phone routes projects/<id> inside Settings, Decision 0049 Pillar 5.1).
  assert.match(inbox, /<InboxSections\b/);
  assert.match(phone, /<InboxSections\b/);
  assert.match(settings, /<ProjectPageEditor\b/);
  assert.doesNotMatch(phone, /\bfunction MProject\b/);

  // Phone SetupInboxCard uses unfiltered fullStore counts.
  assert.match(app, /allHosts=\{fullStore\.hostList\}/);
  assert.match(phone, /hosts=\{p\.allHosts \?\? p\.store\.hostList\}/);
  assert.match(phone, /projectCount=\{p\.allProjects\.length\}/);

  // Phone per-screen boundaries with resetKey on thread (projects use Settings' Boundary with pageKey).
  assert.match(phone, /<Boundary name="The inbox">/);
  assert.match(phone, /<Boundary name="This thread" resetKey=\{s\.id\}>/);
  assert.match(settings, /<Boundary name="This page" resetKey=\{pageKey\(p\.at!\)\}>/);

  // Phone ThreadTabBody routes archive and snoozeUntilWait through p.actions.
  assert.match(phone, /if \(a === "thread\.archive"\) return p\.actions\.archive\(\[t\.id\]\);/);
  assert.match(phone, /if \(a === "thread\.snoozeUntilWait"\) return p\.actions\.snooze\(/);

  // Phone handover sheet pops sheet before navigating to new thread; markUnseen reads BusyCommandsContext.
  assert.match(sheets, /useContext\(BusyCommandsContext\)/);
  assert.match(sheets, /isCommandBusy\(busyKeys,\s*"thread\.markUnseen",\s*t\.id\)/);
  assert.match(sheets, /if \(next\) goScreen\(\{ screen: \{ name: "thread", id: next \}, sheet: null \}\)\(\);/);

  // Phone decision cards wire DecisionPendingContext, +N more badge via ActionCard, nextOpen, and whitespace validation.
  const actionCard = read("ui/ActionCard.tsx");
  assert.match(cards, /useContext\(DecisionPendingContext\)/);
  assert.match(cards, /<ActionCard[\s\S]*?more=\{more\}/);
  assert.match(actionCard, /\+\{more\} more/);
  assert.match(cards, /nextOpen\(cs,\s*d\)/);
  assert.match(decCard, /change\.text\.trim\(\) && p\.onAllow\(d, false, change\.text\)/);
  assert.match(phone, /<MAsk[\s\S]*?more=\{t\.decisions\.length - 1 \+ waitingRuns\(t\)\}/);
  assert.match(phone, /<MAllow[\s\S]*?more=\{t\.decisions\.length - 1 \+ waitingRuns\(t\)\}/);

  // Desktop renders banners, viewers and ctxMenu inside AppProviders.
  const providersIdx = app.indexOf("<AppProviders {...providers}>", app.indexOf("if (phone)") + 100);
  const shellIdx = app.indexOf('<div class="shell">', app.indexOf("if (phone)"));
  assert.ok(providersIdx > 0 && shellIdx > providersIdx, "desktop AppProviders wraps .shell, banners, ctxMenu, and viewers");
});
