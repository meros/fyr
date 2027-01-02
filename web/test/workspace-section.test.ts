// V0.workspace-section: the inbox's Workspaces section on both fronts: which thread is drawn where, each once, the words on
// a workspace's row, its folds, the walk, and the number of Your move.
import test from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { withMount } from "./dom.ts";
import { fakeApi, type Calls } from "./phone-props.ts";
import { needsThread, TH, thread } from "./helpers.ts";
import { ApiContext } from "../src/api/api-context.ts";
import { GoalsContext, type GoalsShell } from "../src/app/app-goals.tsx";
import { ThreadsContext } from "../src/features/thread/thread-context.ts";
import { decodeGoals, elsewhereLine, goalAskRows, goalRow, goalsByThread, groupLine, restLine, type Goal } from "../src/features/goals/goals.ts";
import { bulkSettle, flatOrder, restKey, rowKey, sectionOf, sections, settleGroupToSettle, type Grouping, type Sections } from "../src/features/inbox/inbox-order.ts";
import { groupView, heldIds, inboxSectionView } from "../src/features/inbox/inbox-sections.ts";
import { InboxSections, type RowContext } from "../src/features/inbox/inbox-sections.tsx";
import { ThreadRow } from "../src/features/inbox/row-ui.tsx";
import { decodeUnfolded, guestOf, stepRow, toggledFold } from "../src/features/inbox/selection.ts";
import { placeOf, stillRows } from "../src/features/inbox/still-list.ts";
import type { QueueEntry } from "../src/features/inbox/slot-queue.ts";
import { finishCovers, finishing, startRound, yourMoves } from "../src/features/round/round.ts";
import type { Thread } from "../src/state/types/thread.ts";

const NOW = Date.parse("2026-11-14T10:00:00Z");
const AT = "2026-11-14T08:00:00Z";
const goal = (o: Record<string, unknown> = {}): Goal =>
  decodeGoals([{ id: "goal_a", title: "Ship the importer", lead: "lead", threads: ["lead", "ask", "move", "wait", "stop", "done", "snz", "old", "pin"], points: [], createdAt: AT, updatedAt: AT, activityAt: AT, done: 0, section: "needs", needs: { answer: 1 }, moving: 3, ...o }], TH)[0];
const lead = thread("lead", "working", "working", { title: "Lead" });
const ask = needsThread("ask", "asking", "answer", { title: "CSV reader" });
const move = thread("move", "working", "working", { title: "Faster orders" });
const wait = thread("wait", "waiting", "working", { title: "Soak test" });
const stop = thread("stop", "seen", "seen", { attention: { state: "seen", section: "seen", reason: "", group: "stopped" } } as never);
const done = thread("done", "done", "seen");
const snz = thread("snz", "snoozed", "snoozed");
const old = thread("old", "settled", "settled");
const pin = thread("pin", "working", "working", { pinnedAt: AT });
const other = thread("other", "working", "working");
const MEMBERS = [lead, ask, move, wait, stop, done, snz, old, pin];
const ids = (l: readonly Thread[]) => l.map((t) => t.id);

/** The rows as app-state.tsx puts them together: the threads, each workspace's fixed row, and what it asks. */
function inbox(ts: Thread[], goals: Goal[], grouping: Grouping = {}, queue: QueueEntry[] = []): Sections {
  const map: Record<string, Thread> = Object.fromEntries(ts.map((t) => [t.id, t]));
  const asks = goalAskRows(goals);
  const of = goalsByThread(goals);
  const covered = new Set(ts.filter((t) => finishCovers(t, of, finishing(asks))).map((t) => t.id));
  const all = { ...map };
  for (const g of goals) all[g.id] = goalRow(g, map);
  for (const t of asks) all[rowKey(t)] = t;
  return sections(all, queue, {}, { covered, ...grouping });
}

test("each thread is drawn once: Pinned, Your move, or its workspace's group", () => {
  const sec = inbox([...MEMBERS, other], [goal()]);
  const g = sec.groups.goal_a;
  assert.deepEqual(ids(sec.pinned), ["pin"]);
  assert.deepEqual(ids(sec.needs), ["ask"]);
  assert.deepEqual(ids(sec.workspaces), ["goal_a"]);
  assert.deepEqual(ids(g.members), ["lead", "move", "wait", "stop"], "in the order they joined");
  assert.deepEqual(ids(g.rest), ["done", "snz", "old"]);
  assert.deepEqual([g.yours, ids(g.pinned)], [1, ["pin"]]);
  assert.deepEqual(ids(sec.working).sort(), ["other", "pin"], "Moving keeps the threads of no workspace; its rows leave the pinned one out");
  assert.deepEqual([sec.seen, sec.stopped, sec.snoozed, sec.settled], [[], [], [], []]);
  const walk = flatOrder(sec);
  assert.equal(new Set(walk).size, walk.length);
  assert.deepEqual([...walk].sort(), ["goal_a", ...ids(MEMBERS), "other"].sort());
});

test("without an open workspace the sections are the threads as they were", () => {
  const sec = sections(Object.fromEntries([...MEMBERS, other].map((t) => [t.id, t])));
  assert.deepEqual([sec.workspaces, sec.groups], [[], {}]);
  assert.deepEqual(ids(sec.needs), ["ask"]);
  assert.ok(ids(sec.working).includes("move"));
});

test("workspaces and their threads keep their order, whatever happens in them", () => {
  const a = goal({ threads: ["lead", "move"] });
  const b = goal({ id: "goal_b", lead: "", threads: ["wait"], createdAt: "2026-11-14T09:00:00Z" });
  const before = inbox([lead, move, wait], [b, a]);
  assert.deepEqual(ids(before.workspaces), ["goal_a", "goal_b"], "the oldest first");
  const news = { ...lead, activityAt: "2026-11-14T09:59:00Z", running: true, runStartedAt: "2026-11-14T09:59:00Z" };
  const after = inbox([move, wait, news], [goal({ threads: ["lead", "move"], activityAt: "2026-11-14T09:59:00Z" }), b]);
  assert.deepEqual(flatOrder(after), flatOrder(before));
});

test("what the workspace asks itself is one row of Your move, counted once", () => {
  const offer = needsThread("ask", "blocked", "settle", { settleAsk: { at: AT, why: "done" } } as never);
  const g = goal({ threads: ["ask", "done"], offer: true, needs: { settle: 1 } });
  const sec = inbox([offer, done], [g]);
  assert.deepEqual(ids(sec.needs), ["goal_a"], "Close answers its thread's settle offer too, so that has no row");
  assert.deepEqual([sectionOf(sec.needs[0]), sectionOf(sec.workspaces[0])], ["needs", "workspaces"]);
  assert.deepEqual([sec.groups.goal_a.yours, ids(sec.groups.goal_a.rest)], [1, ["ask", "done"]]);
  const threads = [offer, done, ...goalAskRows([g])];
  assert.equal(yourMoves(threads, goalsByThread([g])).length, sec.needs.length);
  assert.equal(startRound(threads, goalsByThread([g])).items.length, sec.needs.length);
  assert.deepEqual(settleGroupToSettle(sec.needs), { ids: [], any: false }, "Settle all leaves a workspace alone");
  assert.deepEqual(flatOrder(sec, undefined, new Set()), ["goal_a"], "the walk has it once, in Your move");
  assert.deepEqual(flatOrder(sec, { needs: 0 }, new Set()), ["goal_a"], "with Your move folded, at its fixed row");
});

test("the walk goes over what is drawn, and from a folded thread on from its place", () => {
  const sec = inbox([lead, move, done, other], [goal({ threads: ["lead", "move", "done"], needs: {}, section: "working" })]);
  const all = flatOrder(sec);
  assert.deepEqual(all, ["goal_a", "lead", "move", "done", "other"]);
  const folded = flatOrder(sec, {}, new Set());
  assert.deepEqual(folded, ["goal_a", "other"]);
  assert.deepEqual(flatOrder(sec, {}, new Set(["goal_a"])), ["goal_a", "lead", "move", "other"]);
  assert.deepEqual(flatOrder(sec, {}, new Set(["goal_a", restKey("goal_a")])), all);
  assert.deepEqual(flatOrder(sec, { workspaces: 0 }), ["other"]);
  assert.equal(stepRow(all, folded, "move", 1), "other");
  assert.equal(stepRow(all, folded, "move", -1), "goal_a");
});

test("the current thread shows alone behind a fold, and nothing unfolds", () => {
  const sec = inbox([lead, move, done], [goal({ threads: ["lead", "move", "done"] })]);
  const why = (id: string, unfolded: string[], open = {}) => guestOf(sec, id, null, open, false, new Set(unfolded))?.why;
  assert.equal(why("move", []), "group");
  assert.equal(why("move", ["goal_a"]), undefined);
  assert.equal(why("done", ["goal_a"]), "group");
  assert.equal(why("done", ["goal_a", restKey("goal_a")]), undefined);
  assert.equal(why("move", ["goal_a"], { workspaces: false }), "folded");
  assert.equal(guestOf(sec, "move", null, {}, true, new Set()), null, "the phone marks no row");
  const o = { threads: {}, drawn: heldIds(sec), now: NOW };
  const v = groupView(goal(), sec.groups.goal_a, { ...o, unfolded: new Set(), guest: { id: "move", why: "group" } });
  assert.deepEqual([v.open, ids(v.members), ids(v.rest)], [false, ["move"], []]);
});

test("an answered thread goes to its group, and the walk goes on from its place in Your move", () => {
  const next = needsThread("next", "asking", "answer", { activityAt: "2026-11-14T09:00:00Z" });
  const g = goal({ threads: ["lead", "ask"] });
  const place = placeOf(inbox([lead, ask, next], [g]), "ask");
  assert.deepEqual([place?.section, place?.index], ["needs", 0]);
  const live = inbox([lead, { ...ask, attention: { state: "working", section: "working", reason: "" } }, next], [g]);
  assert.deepEqual(ids(live.groups.goal_a.members), ["lead", "ask"]);
  assert.equal(stepRow(flatOrder(stillRows(live, place)), flatOrder(live, {}, new Set()), "ask", 1), "next");
  // and the other way: a row of the group that comes to ask
  const was = placeOf(inbox([lead, move, wait], [goal({ threads: ["lead", "move", "wait"] })]), "move");
  assert.deepEqual([was?.section, was?.index, was?.group], ["workspaces", 1, "goal_a"]);
  const asks = inbox([lead, needsThread("move", "asking", "answer"), wait], [goal({ threads: ["lead", "move", "wait"] })]);
  assert.equal(stepRow(flatOrder(stillRows(asks, was)), flatOrder(asks), "move", 1), "wait");
});

test("a search shows what it found on its own row, never behind a fold", () => {
  const sec = inbox([lead, move, ask], [goal({ threads: ["lead", "move", "ask"] })], { lone: new Set(["move"]) });
  assert.deepEqual([ids(sec.working), ids(sec.groups.goal_a.members), sec.groups.goal_a.lone], [["move"], ["lead"], 1]);
  assert.deepEqual(ids(sec.needs), ["ask"]);
});

test("the row's words: where the owner finds what waits, then what stands still, then what moves", () => {
  const words = (ts: Thread[], o: Record<string, unknown> = {}, open = false) => {
    const g = goal({ threads: ids(ts), ...(ts.includes(lead) ? {} : { lead: "" }), ...o });
    return groupLine(g, inbox(ts, [g]).groups.goal_a, Object.fromEntries(ts.map((t) => [t.id, t])), open);
  };
  const held = thread("held", "waiting", "working", { attention: { state: "waiting", section: "working", reason: "", group: "hold" } } as never);
  assert.equal(words([lead, ask, move, stop, held]), "1 in Your move · 1 stopped · 1 on hold · 2 moving: Faster orders");
  assert.equal(words([lead, ask, move], {}, true), "1 in Your move · 2 moving", "unfolded, the rows name them");
  assert.equal(words([lead]), "1 moving");
  assert.equal(words([needsThread("pin", "asking", "answer", { pinnedAt: AT })]), "1 pinned waits for you");
  assert.equal(words([done, snz, old]), "1 finished, 1 unread · 1 snoozed · 1 settled");
  assert.equal(words([]), "No threads yet");
  assert.equal(restLine({ rest: [] }), "");
  assert.equal(elsewhereLine({ yours: 2, pinned: [pin], lone: 1 }, { filter: 3, quiet: 1 }), "2 wait in Your move · 1 pinned at the top · 1 found by the search, below · 3 hidden by the filters · 1 in quiet hours");
});

test("a thread the filters or quiet hours hide is counted in its group, and says which", () => {
  const quiet = thread("quiet", "working", "working", { quietUntil: "2026-11-14T12:00:00Z" } as never);
  const g = goal({ threads: ["lead", "move", "quiet", "ask", "gone"] });
  const sec = inbox([lead], [g]);
  const threads = { lead, move, quiet, ask, gone: { ...old, id: "gone", archivedAt: AT } };
  const v = groupView(g, sec.groups.goal_a, { unfolded: new Set(["goal_a"]), guest: null, threads, drawn: heldIds(sec), now: NOW });
  assert.deepEqual(v.hidden, { filter: 2, quiet: 1 });
  assert.equal(v.any, true);
  const none = groupView(goal({ lead: "", threads: [] }), inbox([], [goal({ lead: "", threads: [] })]).groups.goal_a, { unfolded: new Set(), guest: null, threads, drawn: new Set(), now: NOW });
  assert.equal(none.any, false, "no thread: no arrow");
});

test("the queue is ordered from Moving, also when all its threads are rows of a workspace", () => {
  const queue: QueueEntry[] = ["move", "wait"].map((owner, i) => ({ host: "h1", owner, kind: "test", pos: i + 1, priority: false }));
  const sec = inbox([lead, move, wait], [goal({ threads: ["lead", "move", "wait"] })], {}, queue);
  const at = (ordering: boolean) => inboxSectionView({ key: "working", sec, rows: sec, open: { working: false }, expanded: {}, guest: null, queue, ordering, now: NOW, phone: false });
  assert.deepEqual([at(false).reorder, at(false).rows.length], [true, 0]);
  assert.deepEqual([at(true).ord, ids(at(true).inQueue), at(true).hasMore], [true, ["move", "wait"], false]);
  const queuedDone = inbox([done], [goal({ threads: ["done"] })], {}, [{ ...queue[0], owner: "done" }]);
  assert.deepEqual(ids(queuedDone.groups.goal_a.members), ["done"], "a queued thread moves");
});

test("the folds are the owner's: stored by press, and junk is all folded", () => {
  const one = toggledFold(new Set(), "goal_a");
  assert.deepEqual([...one], ["goal_a"]);
  assert.deepEqual([...toggledFold(one, "goal_a")], []);
  assert.equal(toggledFold(new Set(Array.from({ length: 300 }, (_, i) => `g${i}`)), "new").size, 200);
  assert.deepEqual([...decodeUnfolded(["goal_a", 3])!], ["goal_a"]);
  assert.equal(decodeUnfolded({}), undefined);
});

test("both fronts: the arrow is a button that folds, a waiting thread names its workspace, no workspace has no section", () => {
  const long = "A very long workspace title that a narrow phone has no room for at all";
  const g = goal({ title: long });
  const sec = inbox([...MEMBERS, other], [g]);
  const threads = Object.fromEntries(MEMBERS.map((t) => [t.id, t]));
  for (const phone of [false, true]) {
    const pressed: string[] = [];
    const drawn = new Map<string, RowContext>();
    const props = (rows: Sections, unfolded: string[]) => ({
      sec: rows, yours: 1, rows, guest: null, now: NOW, open: { working: true }, expanded: {}, unfolded: new Set(unfolded), onFold: (k: string) => void pressed.push(k), onToggle() {}, onExpand() {}, onOpenThread() {},
      renderRow: (t: Thread, ctx: RowContext) => (drawn.set(t.id, ctx), h("div", { "data-row": t.id }, ctx.lead)),
    });
    const draw = (rows: Sections, unfolded: string[]) =>
      h(ApiContext.Provider, { value: fakeApi([] as Calls) }, h(ThreadsContext.Provider, { value: threads }, h(GoalsContext.Provider, { value: { of: goalsByThread([g]) } as unknown as GoalsShell }, h(InboxSections, props(rows, unfolded)))));
    const front = { front: phone ? ("phone" as const) : ("desktop" as const) };
    withMount(draw(sec, []), (m) => {
      const arrow = m.one("button.wsf");
      assert.equal(arrow.getAttribute("aria-expanded"), "false");
      assert.match(arrow.getAttribute("aria-label") ?? "", /^Show the threads of A very long/);
      assert.ok(!drawn.has("move") && drawn.has("other"));
      assert.deepEqual([drawn.get("ask")?.ws, drawn.get("pin")?.ws, drawn.get("other")?.ws], [long, long, undefined]);
    }, front);
    withMount(draw(sec, ["goal_a"]), (m) => {
      assert.ok(drawn.has("move") && !drawn.has("done"));
      assert.equal(drawn.get("move")?.ws, undefined, "in its group the row does not repeat it");
      assert.match(m.one(".wsn").text, /1 waits in Your move/);
      assert.match(m.one("button.wsr").text, /1 finished, 1 unread · 1 snoozed · 1 settled/);
    }, front);
    withMount(draw(sections({ other }), []), (m) => assert.doesNotMatch(m.text(), /Workspaces/), front);
    assert.deepEqual(pressed, []);
  }
});

test("⇧E over a group settles what a sweep settles", () => {
  const seen = thread("seen", "seen", "seen");
  const g = inbox([lead, stop, done, seen], [goal({ threads: ["lead", "stop", "done", "seen"] })]).groups.goal_a;
  assert.deepEqual(bulkSettle([...g.members, ...g.rest], true).ids.filter((id) => id !== "lead"), ["seen"]);
});

// V0.lead-row: the lead is the group's first row, wherever it joined and also when its work is over.
test("the lead stands first in its group, also when it is finished or settled, and is not counted as moving", () => {
  const late = { threads: ["move", "done", "lead"], needs: {} };
  const at = (l: Thread) => inbox([move, done, l], [goal(late)]).groups.goal_a;
  for (const l of [lead, thread("lead", "done", "seen"), thread("lead", "settled", "settled")]) assert.deepEqual([ids(at(l).members), ids(at(l).rest)], [["lead", "move"], ["done"]], l.attention.state);
  assert.deepEqual(ids(at(thread("lead", "snoozed", "snoozed")).rest), ["lead", "done"], "what the owner snoozed is put away");
  const ownerLed = inbox([move, done, thread("lead", "settled", "settled")], [goal({ ...late, lead: "" })]).groups.goal_a;
  assert.deepEqual([ids(ownerLed.members), ids(ownerLed.rest)], [["move"], ["done", "lead"]]);
  const words = (l: Thread, ts: Thread[]) => {
    const g = goal({ threads: [...ids(ts), "lead"], needs: {} });
    return groupLine(g, inbox([...ts, l], [g]).groups.goal_a, {}, true);
  };
  assert.equal(words(thread("lead", "settled", "settled"), [move]), "1 moving");
  assert.equal(words(thread("lead", "done", "seen"), [old]), "1 finished, 1 unread · 1 settled");
});

test("both fronts: the lead's row has a mark and \"Lead\" in its group, its own title outside it, and no merged tag", () => {
  const pr = { url: "https://github.com/acme/web/pull/7", repo: "acme/web", number: 7, state: "MERGED" };
  const t = thread("lead", "working", "working", { title: "Ship the importer", pr } as never);
  for (const front of ["desktop", "phone"] as const) {
    const row = (o: Record<string, unknown>, x: Thread = t) => h(ApiContext.Provider, { value: fakeApi([] as Calls) }, h(ThreadRow, { t: x, now: NOW, ...o }));
    withMount(row({ leads: true }), (m) => {
      assert.equal(m.one(".hd .t").text, "Lead");
      assert.ok(m.one(".ldmark"));
      assert.doesNotMatch(m.text(), /Ship the importer|merged/);
    }, { front });
    withMount(row({ leads: true, ws: "Ship the importer" }, { ...t, attention: { state: "asking", section: "needs", group: "answer", reason: "" } } as Thread), (m) => {
      assert.equal(m.one(".hd .t").text, "Ship the importer");
      assert.equal(m.one(".ldmark").getAttribute("aria-label"), "Lead", "not by shape or colour alone");
    }, { front });
    withMount(row({}), (m) => assert.match(m.text(), /Ship the importer.*merged/s, "a worker keeps its tag"), { front });
  }
});
