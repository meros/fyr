// V0.189, V0.ux-inbox-vocabulary-queue: Finished merges unread and seen threads into one section ("seen", g2),
// sorting unread rows first (with bold title + unread dot), preserving Mark seen / Mark unseen and V0.189 sweep safety.
import { test } from "node:test";
import assert from "node:assert/strict";
import { SECTIONS, bulkSettle, bulkSettleText, finishedToSettle, flatOrder, isOpen, isUnread, sectionOf, sections, selectAllIds, sweptUnread } from "../src/features/inbox/inbox-order.ts";
import { keyHints } from "../src/app/keys.ts";
import { flatMenuItems, seenToggle, threadMenu } from "../src/ui/menu.ts";
import { changeChip } from "../src/features/thread/offers.ts";
import { filterEmpty, inView } from "../src/features/inbox/filters.ts";
import { decodeSectionOpen, foldedRow } from "../src/features/inbox/selection.ts";
import type { Change } from "../src/state/types/change.ts";
import type { Thread } from "../src/state/types/thread.ts";
import { thread } from "./helpers.ts";

const byId = (...ts: Thread[]) => Object.fromEntries(ts.map((t) => [t.id, t]));
const unread = (id: string, extra = {}) => thread(id, "done", "seen", extra);
const seen = (id: string, extra = {}) => thread(id, "seen", "seen", extra);
const ids = (l: Thread[]) => l.map((t) => t.id);

test("finished unread threads sit first inside Finished, ahead of seen threads", () => {
  const sec = sections(byId(seen("s"), unread("u")));
  assert.deepEqual(ids(sec.seen), ["u", "s"]);
  assert.equal(isUnread(unread("u")), true);
  assert.equal(isUnread(seen("s")), false);
  assert.deepEqual(ids(sec.needs), [], "V0.101 stands: a finished thread does not go back to Your move");
});

test("an older host's done thread lands in Finished as unread: only state and section are read", () => {
  const dto = { state: "done", section: "seen" } as Thread["attention"];
  const old = { ...seen("old"), attention: dto };
  assert.equal(sectionOf(old), "seen");
  assert.equal(isUnread(old), true);
});

test("opening (Mark seen) moves it from unread to seen inside Finished; Mark unseen flips it back", () => {
  const before = unread("a");
  assert.equal(sectionOf(before), "seen");
  assert.equal(isUnread(before), true);
  const after = { ...before, attention: { state: "seen", section: "seen", reason: "" } } as Thread;
  assert.equal(sectionOf(after), "seen");
  assert.equal(isUnread(after), false);
  assert.equal(isUnread({ ...after, attention: before.attention }), true);
});

test("the linear sections match g1–g6 in exact visual = shortcut order", () => {
  assert.deepEqual(SECTIONS.map((s) => s.key), ["needs", "workspaces", "stopped", "seen", "working", "snoozed", "settled"]);
  const g = Object.fromEntries(SECTIONS.filter((s) => s.g).map((s) => [s.key, s.g]));
  assert.deepEqual(g, { needs: "1", workspaces: "w", stopped: "2", seen: "3", working: "4", snoozed: "5", settled: "6" });
  const help = keyHints({ zone: "list", view: null, card: null, hasSelection: false, picked: 0, failed: false, undo: false, running: false, inText: false } as never);
  assert.ok(help.some(([k]) => k === "g1–6"), "the shortcuts help lists g1–6");
});

test("j/k walks unread rows before seen rows inside Finished; unread peeks above the fold while seen folds by default (V0.calm-5x)", () => {
  const sec = sections(byId(seen("s"), unread("u")));
  assert.deepEqual(flatOrder(sec), ["u", "s"]);
  assert.equal(isOpen("seen", {}), false);
  assert.equal(isOpen("seen", { seen: true }), true);
  assert.equal(isOpen("seen", { seen: false }), false);
  assert.equal(inView(unread("u"), {}), true, "unread peeks above the fold by default");
  assert.equal(inView(seen("s"), {}), false, "seen folds by default");
  assert.equal(inView(unread("u"), { seen: false }), false);
  assert.equal(inView(seen("s"), { seen: false }), false);
  assert.equal(filterEmpty(byId(unread("u")), { hostsOff: ["x"], project: null }, { seen: false }), "1 more in folded section.");
});

test("Finished's fold is remembered and a folded Finished holds the current thread (V0.186)", () => {
  assert.deepEqual(decodeSectionOpen({ seen: false, snoozed: true }), { seen: false, snoozed: true });
  const sec = sections(byId(unread("u"), seen("s")));
  assert.equal(foldedRow(sec, "u", { seen: false })?.section, "seen");
  assert.equal(foldedRow(sec, "s", { seen: false })?.section, "seen");
  assert.equal(foldedRow(sec, "u", { seen: true }), null);
});

test("a snooze that wakes on a finished thread lands in Finished, preserving unread vs seen (V0.185)", () => {
  assert.equal(sectionOf(thread("w", "snoozed", "snoozed")), "snoozed");
  const wUnread = { ...thread("w", "snoozed", "snoozed"), attention: unread("w").attention };
  const wSeen = { ...thread("w", "snoozed", "snoozed"), attention: seen("w").attention };
  assert.equal(sectionOf(wUnread), "seen");
  assert.equal(isUnread(wUnread), true);
  assert.equal(sectionOf(wSeen), "seen");
  assert.equal(isUnread(wSeen), false);
});

test("a pinned unread thread is in the pinned block, and Finished still holds it", () => {
  const sec = sections(byId(unread("p", { pinnedAt: "2026-11-17T09:00:00Z" })));
  assert.deepEqual(ids(sec.pinned), ["p"]);
  assert.deepEqual(ids(sec.seen), ["p"]);
});

test("Finished Settle all sweeps seen threads while excluding unread and pinned threads (V0.189)", () => {
  const pin = { pinnedAt: "2026-11-17T09:00:00Z" };
  const onlyUnread = [unread("u1"), unread("u2")];
  assert.equal(finishedToSettle(onlyUnread).any, false, "no Settle all button when only unread rows exist");
  const mixed = [unread("u"), seen("s"), seen("p", pin)];
  const f = finishedToSettle(mixed);
  assert.equal(f.any, true);
  assert.deepEqual(bulkSettle(mixed, true), { ids: ["s"], kept: 1, unread: 1, running: 0, held: 0, stopped: 0 });
});

test("a sweep leaves Unread alone and says so; threads picked one by one settle even when unread", () => {
  const pin = { pinnedAt: "2026-11-17T09:00:00Z" };
  const ts = [seen("s"), unread("u"), seen("p", pin), unread("up", pin)];
  assert.deepEqual(bulkSettle(ts, true), { ids: ["s"], kept: 2, unread: 1, running: 0, held: 0, stopped: 0 }, "⇧E on a section");
  assert.deepEqual(bulkSettle(ts), { ids: ["s", "u"], kept: 2, unread: 0, running: 0, held: 0, stopped: 0 }, "the owner's own picks");
  assert.equal(bulkSettleText(0, 0, 2), "Nothing settled; 2 unread threads kept");
  assert.equal(bulkSettleText(3, 0, 1), "Settled 3 threads; 1 unread thread kept");
  assert.equal(bulkSettleText(3, 1, 1), "Settled 3 threads; 1 pinned and 1 unread threads kept");
});

test("the phone's Select all leaves unread rows unpicked and counts them; a row tapped after it is the owner's pick", () => {
  const pin = { pinnedAt: "2026-11-17T09:00:00Z" };
  const ts = [seen("s"), unread("u"), unread("v"), unread("up", pin)];
  const picked = selectAllIds(ts);
  assert.deepEqual(picked, ["s", "up"], "a pinned thread stays picked: the settle counts it as pinned (V0.162)");
  assert.equal(sweptUnread(ts, new Set(picked)), 2);
  assert.equal(sweptUnread(ts, new Set([...picked, "u"])), 1);
});

test("the menus offer Mark seen on an unread thread and Mark unseen on a seen one", () => {
  const label = (t: Thread) => flatMenuItems(threadMenu(t)).find((x) => /^mark/.test(x.id))!.label;
  assert.equal(label(unread("u")), "Mark seen");
  assert.equal(label(seen("s")), "Mark unseen");
  assert.equal(seenToggle(unread("u")).action, "thread.markSeen");
  assert.equal(seenToggle(seen("s")).action, "thread.markUnseen");
});

const change = (p: Partial<Change>): Change => ({ id: "c", key: "k", kind: "code", title: "Fix", phase: "working", phaseBy: "agent", createdAt: "2026-11-14T08:00:00Z", updatedAt: "2026-11-14T08:00:00Z", ...p }) as Change;

test("the chip of an open change does not say working: the agent may have stopped", () => {
  const c = changeChip({ changes: [change({})], pr: null }, true)!;
  assert.equal(c.text, "change open");
  assert.doesNotMatch(c.title, /working/);
  assert.equal(changeChip({ changes: [change({})], pr: null })!.text, "Fix · change open");
  assert.equal(changeChip({ changes: [change({ label: "applied" })], pr: null }, true)!.text, "applied", "the agent's own word stays");
  assert.equal(changeChip({ changes: [change({ phase: "review" })], pr: null }, true)!.text, "review");
});
