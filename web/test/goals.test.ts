// V0.goals-client: the goal as both fronts read it: the wire, its row among the threads, its words, what a round asks for
// it, and the offer to make one.
import test from "node:test";
import assert from "node:assert/strict";
import { GOAL_RULES, actsUpTo, decodeInboxView, decodeGoals, donePointsToFold, finishPlan, finishText, foldGoals, goalAsk, goalAskRows, goalCandidates, goalDoneText, goalDraftLine, goalLine, goalNeedsText, goalOffer, goalRow, goalThreads, goalsByThread, isGoalId, looksWith, searchGoals, type Goal } from "../src/features/goals/goals.ts";
import { goalNews, newsLines } from "../src/features/goals/goal-news.ts";
import { leadSays, pointLine, pointThreads, threadLine } from "../src/features/goals/goal-lines.ts";
import { threadActions } from "../src/features/thread/actions.ts";
import { finishCovers, finishing, roundCard, roundGroup, roundOrder, roundLeft, startRound, syncRound, yourMoves } from "../src/features/round/round.ts";
import { pickThreadNotice } from "../src/features/thread/thread-notice.ts";
import { parseUrl } from "../src/app/nav.ts";
import { parseRoute } from "../src/app/route.ts";
import { notificationOptions, parsePayload } from "../src/pwa/push.ts";
import { stampGoals } from "../src/api/hostfeed.ts";
import { applySnapshot, initialStore, moveHostInStore, setGoals, viewOf } from "../src/state/store.ts";
import { finishedToSettle, sections, selectAllIds, settleGroupToSettle } from "../src/features/inbox/inbox-order.ts";
import type { Thread } from "../src/state/types/thread.ts";
import { hid, needsThread, snapshot, TH, thread } from "./helpers.ts";

const wire = (o: Record<string, unknown> = {}) => ({
  id: "goal_00a1",
  title: "Ship the importer",
  lead: "t1",
  threads: ["t1", "t2"],
  points: [
    { id: "p1", text: "CSV files load", by: "claude", state: "done", open: "t2", changes: [{ thread: "t2", change: "c_1", landedAt: "2026-11-14T08:30:00Z" }] },
    { id: "p2", text: "The page looks right", by: "claude", check: true, state: "yours" },
  ],
  createdAt: "2026-11-14T08:00:00Z",
  updatedAt: "2026-11-14T08:00:00Z",
  activityAt: "2026-11-14T08:40:00Z",
  done: 1,
  section: "needs",
  needs: { answer: 1, merge: 1 },
  moving: 0,
  projectId: "p_x",
  ...o,
});
const goal = (o: Record<string, unknown> = {}): Goal => decodeGoals([wire(o)], TH)[0];
const byId = (ts: Thread[]): Record<string, Thread> => Object.fromEntries(ts.map((t) => [t.id, t]));
const t1 = thread("t1", "working", "working", { title: "Lead" });
const t2 = needsThread("t2", "asking", "answer", { title: "CSV reader" });
const t3 = thread("t3", "seen", "seen", { title: "Other" });

test("a host's goals are read as refs, and junk is none", () => {
  const raw = stampGoals({ goals: [wire({ threads: ["t1", "t2"] }), 3, { title: "no id" }] }, hid("H1"));
  const [g, ...rest] = decodeGoals(raw, hid("H1"));
  assert.equal(rest.length, 0);
  assert.equal(g.id, "H1/goal_00a1");
  assert.deepEqual(g.threads, ["H1/t1", "H1/t2"]);
  assert.equal(g.projectId, "H1/p_x");
  assert.equal(g.points[0].open, "H1/t2");
  assert.equal(g.points[0].changes[0].thread, "H1/t2");
  assert.equal(g.points[1].open, undefined);
  assert.ok(isGoalId(g.id) && isGoalId("goal_00a1") && !isGoalId("H1/t1") && !isGoalId(null));
  for (const v of [undefined, null, {}, "x", { goals: {} }]) assert.deepEqual(decodeGoals(v, TH), []);
});

test("the store keeps each host's goals, and an unchanged one keeps its object", () => {
  let s = applySnapshot(initialStore(), snapshot({ threads: [t1, t2], per: { [TH]: { goals: [wire(), wire({ id: "goal_00a2" })] } } }), 0);
  const before = viewOf(s).goals;
  assert.equal(before.length, 2);
  assert.equal(setGoals(s, TH, { goals: [wire(), wire({ id: "goal_00a2" })] }), s);
  s = setGoals(s, TH, { goals: [wire(), wire({ id: "goal_00a2", title: "Renamed" })] });
  assert.equal(viewOf(s).goals[0], before[0]);
  assert.equal(viewOf(s).goals[1].title, "Renamed");
  assert.deepEqual(viewOf(setGoals(s, TH, { goals: [] })).goals, []);
});

test("a host that gets its install id takes its goals along", () => {
  const s = setGoals(applySnapshot(initialStore(), snapshot({}), 0), TH, stampGoals([wire()], TH));
  const [g] = moveHostInStore(s, TH, hid("NEW")).hosts[hid("NEW")].goals;
  assert.deepEqual([g.id, g.hostId, g.lead, g.points[0].open, g.points[0].changes[0].thread], ["NEW/goal_00a1", "NEW", "NEW/t1", "NEW/t2", "NEW/t2"]);
});

test("the words: what it needs, else what moves", () => {
  assert.equal(goalNeedsText(goal()), "1 choice, 1 to merge");
  assert.equal(goalNeedsText(goal({ needs: { answer: 2, run: 1, unblock: 1, check: 1 } })), "2 choices, 1 to run, 1 to unblock, 1 to check");
  assert.equal(goalNeedsText(goal({ needs: { settle: 1 }, offer: true })), "Ready to finish");
  const moving = goal({ needs: {}, section: "working", moving: 1 });
  assert.equal(goalLine(moving, byId([t1, t2])), "The lead is working");
  assert.equal(goalLine(goal({ needs: {}, section: "working", moving: 2 }), {}), "2 threads moving");
  assert.equal(goalLine(goal({ needs: {}, section: "seen" }), {}), "");
  assert.equal(goalDoneText(goal()), "1 of 2 done");
  assert.equal(goalDoneText(goal({ points: [] })), "No list yet");
});

test("V0.goal-progress: several that move are counted by what they do, and the newest that works is named", () => {
  const waits = thread("t3", "waiting", "working", { title: "Soak test" });
  const g = (o: object) => goal({ needs: {}, section: "working", ...o });
  const works = thread("t4", "working", "working", { title: "Faster orders" });
  assert.equal(goalLine(g({ moving: 3, waiting: 1, threads: ["t1", "t4", "t3"] }), byId([t1, waits, works])), "2 working, 1 waiting: Faster orders");
  assert.equal(goalLine(g({ moving: 2, waiting: 2, threads: ["t1", "t3"] }), byId([thread("t1", "waiting", "working"), waits])), "2 waiting: Soak test");
  assert.equal(goalLine(g({ moving: 1, waiting: 1, threads: ["t1"] }), byId([thread("t1", "waiting", "working", { attention: { state: "waiting", section: "working", reason: "Wakes 17:00" } })])), "Wakes 17:00");
});

const point = (o: object) => goal({ points: [{ id: "p1", text: "Orders are fast", by: "claude", state: "open", threads: ["t2"], ...o }] });
const NOW = Date.parse("2026-11-14T10:00:00Z");
const line = (g: Goal, ts: Thread[] = []) => pointLine(g, g.points[0], byId(ts), NOW).filter(Boolean).join(" · ");

test("V0.goal-progress: a point says how far it is, then what happens or is missing; never that begun work is not started", () => {
  const run = thread("t2", "working", "working", { title: "Orders", said: "Moving the last shop." });
  assert.equal(line(point({ state: "moving", open: "t2", begun: true, landed: 3, work: 5 }), [run]), "3 of 5 changes landed · Moving the last shop.");
  assert.equal(line(point({ state: "moving", open: "t2", begun: true }), [{ ...run, said: undefined, activity: "Thinking" }]), "Working: Orders");
  assert.equal(line(point({ state: "moving", open: "t2", begun: true }), [thread("t2", "waiting", "working", { attention: { state: "waiting", section: "working", reason: "Waiting for PR #7 to reach prod" } })]), "Waiting for PR #7 to reach prod");
  assert.equal(line(point({ begun: true, landed: 1, work: 2, missing: "Not landed: Faster totals" })), "1 of 2 changes landed · Not landed: Faster totals");
  assert.equal(line(point({ threads: [] })), "Not started");
  assert.equal(line(point({ begun: true })), "Nobody works on it now");
  assert.match(line(point({ state: "done", begun: true, landed: 2, work: 2, changes: [{ thread: "t2", change: "c", landedAt: "2026-11-14T09:00:00Z" }] })), /^2 changes landed · \S/);
});

test("V0.goal-progress: a check says whether its turn has come; a finished goal says what was left", () => {
  assert.equal(line(point({ check: true, state: "yours", begun: true })), "The work is done: only you can tell");
  assert.equal(line(point({ check: true, threads: [] })), "Only you can tell, once the rest is done");
  const over = (o: object) => line({ ...point(o), finishedAt: "2026-11-14T09:00:00Z" });
  assert.equal(over({ threads: [] }), "No work was linked to it");
  assert.equal(over({ check: true, threads: [] }), "Not ticked");
  assert.equal(over({ begun: true, missing: "The agent says it landed, but Fyr has seen no merge" }), "The agent says it landed, but Fyr has seen no merge");
});

test("V0.goal-progress: the threads behind a point are those linked to it and those of its changes, once each", () => {
  const g = point({ threads: ["t2"], changes: [{ thread: "t2", change: "a" }, { thread: "t1", change: "b" }, { thread: "t3", change: "c", off: true }] });
  assert.deepEqual(pointThreads(g, g.points[0], byId([t1, t2, t3])).map((t) => t.id), ["t2", "t1"]);
  assert.equal(threadLine({ ...t1, activity: "Thinking" }), "Working");
});

test("V0.goal-progress: the lead's words are its last message, without Markdown marks", () => {
  assert.equal(leadSays({ ...t1, summary: "## **6 of 7** points are done, see [the list](https://example.com/x)" }), "6 of 7 points are done, see the list");
  assert.equal(leadSays({ ...t1, summary: "old", said: "`main` is green" }), "main is green");
  assert.equal(leadSays(undefined), "");
});

test("V0.goal-progress: done points fold when several are done and some are left", () => {
  const g = (n: number, of: number, o = {}) => goal({ points: Array.from({ length: of }, (_, i) => ({ id: `p${i}`, text: "x", by: "claude", state: i < n ? "done" : "open" })), ...o });
  assert.equal(donePointsToFold(g(3, 5)).length, 3);
  assert.deepEqual([g(2, 5), g(5, 5), g(3, 5, { finishedAt: "2026-11-14T09:00:00Z" })].map((x) => donePointsToFold(x).length), [0, 0, 0]);
});

test("V0.goal-progress: news says a piece of work once", () => {
  const n = (thread: string, kind: string) => ({ at: "", kind, word: kind, text: "", thread });
  assert.deepEqual(newsLines([n("a", "settled"), n("a", "merged"), n("a", "merged"), n("a", "started"), n("b", "settled"), n("b", "started"), n("c", "started")]).map((x) => x.thread + x.kind), ["amerged", "amerged", "bsettled", "cstarted"]);
});

test("in Goals a goal is one row in place of its threads", () => {
  const all = byId([t1, t2, t3]);
  const g = goal();
  const out = foldGoals(all, [g], all);
  assert.deepEqual(Object.keys(out).sort(), ["goal_00a1", "t3"]);
  const sec = sections(out);
  assert.deepEqual(sec.needs.map((t) => t.id), ["goal_00a1"]);
  assert.equal(goalRow(g, all), out["goal_00a1"], "the same object while nothing on the row changed");
});

test("without a goal, and with a finished one, the list is the threads as they are", () => {
  const all = byId([t1, t2, t3]);
  assert.equal(foldGoals(all, [], all), all);
  assert.equal(foldGoals(all, [goal({ finishedAt: "2026-11-14T09:00:00Z" })], all), all);
});

test("pinned and settled members are behind their goal too; a goal the filters leave nothing of is gone", () => {
  const pinned = { ...t1, pinnedAt: "2026-11-14T08:00:00Z" };
  const settled = thread("t2", "settled", "settled", { settledAt: "2026-11-14T08:50:00Z" });
  const all = byId([pinned, settled, t3]);
  assert.deepEqual(Object.keys(foldGoals(all, [goal()], all)).sort(), ["goal_00a1", "t3"]);
  assert.deepEqual(Object.keys(foldGoals(byId([t3]), [goal()], all)), ["t3"]);
  assert.deepEqual(Object.keys(foldGoals(byId([settled, t3]), [goal()], all)).sort(), ["goal_00a1", "t3"], "one thread in view is enough");
  assert.ok(foldGoals({}, [goal()], {})["goal_00a1"], "its threads are not held here: the goal still shows");
});

test("the row's section, group and icon follow the host's facts", () => {
  const at = (o: Record<string, unknown>, ts: Thread[] = [t1]) => goalRow(goal(o), byId(ts)).attention;
  assert.deepEqual([at({}).state, at({}).group], ["asking", "answer"]);
  assert.equal(at({ needs: { check: 1 } }).group, "approve");
  assert.equal(at({ needs: { unblock: 1, settle: 1 } }).group, "unblock");
  assert.equal(at({ needs: {}, offer: true }).group, "settle");
  assert.equal(at({ section: "working", needs: {}, moving: 1 }).state, "working");
  assert.equal(at({ section: "working", needs: {}, moving: 1 }, [thread("t1", "waiting", "working")]).state, "waiting");
  assert.equal(at({ section: "seen", needs: {}, unread: true }).state, "done");
  assert.equal(at({ section: "seen", needs: {} }).state, "seen");
});

test("no bulk settle takes a goal's row", () => {
  const row = goalRow(goal({ section: "seen", needs: {}, unread: true }), {});
  const offer = goalRow(goal({ needs: {}, offer: true }), {});
  assert.deepEqual(finishedToSettle([row]), { ids: [], any: false });
  assert.deepEqual(settleGroupToSettle([offer]), { ids: [], any: false });
  assert.deepEqual(selectAllIds([row, offer, t3]), ["t3"]);
});

test("search finds a goal by its title and its points, and otherwise its threads", () => {
  const all = byId([t1, t2, t3]);
  const find = (q: string, matches: Thread[]) => Object.keys(searchGoals(byId(matches), [goal()], all, all, q)).sort();
  assert.deepEqual(find("importer", []), ["goal_00a1"]);
  assert.deepEqual(find("csv", [t2]), ["goal_00a1"], "the point has the word: the goal stands for its thread");
  assert.deepEqual(find("reader", [t2]), ["t2"]);
  assert.deepEqual(Object.keys(searchGoals({}, [goal()], byId([t3]), all, "importer")), [], "not past the filter");
});

test("what only the owner does for the goal: finish it, or judge a check", () => {
  assert.equal(goalAsk(goal())?.point?.id, "p2");
  assert.equal(goalAsk(goal({ offer: true }))?.kind, "finish");
  assert.equal(goalAsk(goal({ offer: true, finishedAt: "2026-11-14T09:00:00Z" })), null);
  const [row] = goalAskRows([goal({ offer: true })]);
  assert.deepEqual([row.attention.section, row.attention.word, row.attention.group], ["needs", "Finish", "settle"]);
  assert.deepEqual(goalAskRows([goal({ points: [] })]), []);
});

test("Finish says what settles, what stops and what stays", () => {
  const run = { ...t1, running: true };
  const all = byId([run, { ...t2, pinnedAt: "2026-11-14T08:00:00Z" }]);
  const p = finishPlan(goal(), all);
  assert.deepEqual([p.settle.map((t) => t.id), p.stops.map((t) => t.id), p.kept], [["t1"], ["t1"], 1]);
  assert.equal(finishText(p), "Settles its 1 thread. 1 pinned stays. You can undo it.");
  assert.equal(finishText({ settle: [], kept: 0 }), "Its threads are settled already. You can undo it.");
});

test("the offer comes with the third started thread, once, and never for a thread in a goal", () => {
  const p = thread("p", "working", "working");
  const kids = (n: number) => Array.from({ length: n }, (_, i) => thread(`k${i}`, "seen", "seen", { parent: "p" }));
  const offer = (n: number, t = p, gs: Goal[] = []) => goalOffer(t, byId([t, ...kids(n)]), goalsByThread(gs));
  assert.equal(offer(2), 0);
  assert.equal(offer(3), 3);
  assert.equal(offer(4, { ...p, noGoalOffer: true }), 0);
  assert.equal(offer(4, { ...p, settledAt: "2026-11-14T08:00:00Z" }), 0);
  assert.equal(offer(4, p, [goal({ threads: ["t1", "p"] })]), 0);
});

test("the threads to tick: kin first, then the project's; not another host's, nor one in an open goal", () => {
  const me = thread("me", "working", "working", { projectId: "px" });
  const all = byId([
    me,
    thread("kid", "settled", "settled", { parent: "me", settledAt: "2026-11-14T08:00:00Z" }),
    thread("grandkid", "seen", "seen", { parent: "kid" }),
    thread("same", "seen", "seen", { projectId: "px" }),
    thread("old", "settled", "settled", { projectId: "px", settledAt: "2026-11-14T08:00:00Z" }),
    thread("else", "seen", "seen", { projectId: "py" }),
    thread("far", "seen", "seen", { projectId: "px", hostId: hid("H2") }),
    thread("taken", "seen", "seen", { parent: "me" }),
  ]);
  const c = goalCandidates(me, all, goalsByThread([goal({ lead: "taken", threads: ["taken"] })]));
  assert.deepEqual(c.related.map((t) => t.id).sort(), ["grandkid", "kid"]);
  assert.deepEqual(c.project.map((t) => t.id), ["same"]);
});

test("since the owner last looked: facts of its own threads, newest first", () => {
  const since = Date.parse("2026-11-14T08:00:00Z");
  const now = Date.parse("2026-11-14T10:00:00Z");
  const all = byId([
    t1,
    thread("t2", "settled", "settled", { title: "CSV reader", createdAt: "2026-11-14T08:10:00Z", settledAt: "2026-11-14T09:00:00Z" }),
    thread("t3", "settled", "settled", { settledAt: "2026-11-14T09:00:00Z" }),
  ]);
  assert.deepEqual(goalNews(goal(), all, [], since, now).map((n) => `${n.word} ${n.text}`), ["Settled CSV reader", "Started CSV reader"]);
  assert.deepEqual(goalNews(goal(), all, [], now, now), []);
});

test("its threads: those that wait, what moves, then the rest", () => {
  const done = thread("t9", "seen", "seen");
  assert.deepEqual(goalThreads(goal({ threads: ["t1", "t9", "t2"] }), byId([t1, t2, done])).map((t) => t.id), ["t2", "t1", "t9"]);
});

test("a draft says whose words it is in until the owner changes it", () => {
  assert.match(goalDraftLine(goal({ points: [{ id: "p1", text: "x", by: "claude", state: "moving" }] })), /your words/);
  assert.match(goalDraftLine(goal({ points: [] })), /lead thread writes/);
  assert.equal(goalDraftLine(goal({ points: [{ id: "p1", text: "x", by: "owner", state: "open" }] })), "");
  assert.equal(goalDraftLine(goal({ points: [{ id: "p1", text: "x", by: "claude", state: "moving", landed: 1, work: 2 }] })), "", "work has landed: no draft");
});

test("a thread's goal is the open one before a finished one", () => {
  const old = goal({ id: "goal_01", finishedAt: "2026-11-14T09:00:00Z" });
  assert.equal(goalsByThread([goal(), old]).get("t2")?.id, "goal_00a1");
  assert.equal(goalsByThread([old]).get("t2")?.id, "goal_01");
  assert.deepEqual([decodeInboxView(null), decodeInboxView("threads"), decodeInboxView("x")], ["goals", "threads", "goals"]);
});

test("V0.goals-client: the round keeps a goal's threads together, and asks for the goal itself last once", () => {
  const ask = (id: string, projectId: string, m: number) => needsThread(id, "asking", "answer", { projectId, activityAt: `2026-11-14T09:0${m}:00Z`, decisions: [{ id: `d-${id}`, kind: "ask", questions: [{ question: "Which?", options: [{ label: "A" }] }] }] });
  const ts = [ask("t1", "p_a", 5), ask("x", "p_b", 6), ask("t2", "p_b", 7)];
  const g = goal();
  const of = goalsByThread([g]);
  const at = (l: Thread[]) => l.map((t) => t.id).join();
  const order = at(roundOrder(ts, of));
  assert.ok(order.includes("t1,t2") || order.includes("t2,t1"), order);
  assert.equal(roundGroup(ts[0], of), g.id);
  assert.equal(roundGroup(ts[0], goalsByThread([goal({ finishedAt: "2026-11-14T09:00:00Z" })])), "p_a", "a finished goal groups nothing");
  const [own] = goalAskRows([goal({ offer: true })]);
  assert.equal(roundCard(own)?.kind, "finish");
  const [check] = goalAskRows([g]);
  assert.equal(roundCard(check)?.kind, "check");
  assert.notEqual(roundCard(own)?.key, roundCard(check)?.key);
  const done = needsThread("t2", "blocked", "settle", { settleAsk: { at: "2026-11-14T09:03:00Z", why: "done" } });
  assert.equal(at(roundOrder([done, own], goalsByThread([goal({ offer: true })]))), own.id, "Finish settles its threads: one press, not two");
  assert.equal(at(roundOrder([done], of)), "t2");
  assert.ok(finishCovers(done, of, finishing([own])) && !finishCovers(done, of, finishing([check])) && !finishCovers(ts[0], of, finishing([own])));
  // V0.one-needs-count: the number shown anywhere is what a fresh round holds; with no Finish card in the list (All
  // threads) a settle offer counts for itself.
  const offered = goalsByThread([goal({ offer: true })]);
  const [a, x] = ts;
  for (const [rows, n] of [[[a, x, done, own], 3], [[a, x, done], 3], [[done], 1], [[], 0]] as [Thread[], number][]) {
    assert.equal(yourMoves(rows, offered).length, n);
    assert.equal(roundLeft(startRound(rows, offered)), n);
  }
  // An arrival from the goal goes last; the card in view stays (SPEC U26).
  const r = startRound([ts[1]], of);
  const next = syncRound(r, new Set([ts[1], own].map((t) => roundCard(t)!.key)), [own], true, of);
  assert.equal(next.at, r.at);
  assert.equal(next.items.at(-1)?.thread, own.id);
});

test("V0.goals-client: the menu makes, opens and leaves a goal; the lead cannot leave it", () => {
  const ids = (t: Thread, g?: Goal) => threadActions(t, "row", g).map((a) => a.id);
  assert.ok(ids(t1).includes("makeGoal") && !ids(t1).includes("openGoal"));
  assert.ok(ids(t1, goal()).includes("openGoal") && !ids(t1, goal()).includes("leaveGoal") && !ids(t1, goal()).includes("makeGoal"));
  assert.ok(ids(t2, goal()).includes("leaveGoal"));
  const done = ids(t2, goal({ finishedAt: "2026-11-14T09:00:00Z" }));
  assert.ok(done.includes("openGoal") && done.includes("makeGoal") && !done.includes("leaveGoal"));
});

test("V0.goals-client: the offer is the last notice, and waits for a card on the phone", () => {
  const none = { hasUndeclared: false, hasLeftovers: false, hasHandover: false, hasArrived: false, hasGoalOffer: true };
  assert.equal(pickThreadNotice(none), "goal");
  assert.equal(pickThreadNotice({ ...none, hasArrived: true }), "arrived");
  assert.equal(pickThreadNotice({ ...none, cardOpen: true }), null);
});

test("V0.goals-client: a device keeps its last look at the newest hundred goals", () => {
  assert.deepEqual(looksWith({ a: 1, b: 2 }, "a", 9), { a: 9, b: 2 });
  const many = Object.fromEntries(Array.from({ length: 120 }, (_, i) => [`g${i}`, i]));
  const out = looksWith(many, "new", 500);
  assert.equal(Object.keys(out).length, 100);
  assert.ok(out.new === 500 && out.g119 === 119 && !("g0" in out));
});

// V0.goal-rules-client
test("a goal's rules and what was done by them are read from the host; junk and an older host are off", () => {
  const at = (n: number) => `2026-11-14T08:0${n}:00Z`;
  const raw = stampGoals([wire({ rules: { settle: at(1), other: at(1), hold: 3 }, still: "t1", acts: [{ thread: "t2", rule: "settle", at: at(3), undo: true }, { thread: "t1", rule: "restart", at: at(2) }, { thread: "t1", rule: "nuke", at: at(1) }, 4] })], hid("H1"));
  const [g] = decodeGoals(raw, hid("H1"));
  assert.deepEqual(g.rules, { settle: at(1) });
  assert.deepEqual(g.acts, [{ thread: "H1/t2", rule: "settle", at: at(3), undo: true }, { thread: "H1/t1", rule: "restart", at: at(2) }]);
  assert.deepEqual([goal().rules, goal().acts], [{}, []]);
  // An act that comes while the page is open waits: the page shows up to the newest it opened with.
  assert.deepEqual(actsUpTo(g.acts, at(2)).map((a) => a.rule), ["restart"]);
  assert.equal(actsUpTo(g.acts, at(3)).length, 2);
  assert.deepEqual(actsUpTo(g.acts, ""), []);
});

test("the switches are the three rules the host has, and none is about a merge or a question", () => {
  assert.deepEqual(GOAL_RULES.map((r) => r.rule), ["settle", "restart", "hold"]);
});

// V0.workspace-core: owner-led workspaces (lead: ""), projects[], stackId, runs[], capabilities.workspaces,
// and 0-thread open workspaces sitting in WorkingSec (waiting: "No threads yet").
test("V0.workspace-core: stampGoals and decodeGoals preserve lead: \"\", projects[], stackId, and point runs[]", () => {
  const raw = stampGoals(
    {
      goals: [
        wire({
          id: "goal_ws1",
          lead: "",
          threads: [],
          projects: ["p_wm", "p_bar"],
          stackId: "stk_1",
          section: "working",
          needs: {},
          moving: 0,
          points: [
            {
              id: "p1",
              text: "Smoke test passes",
              by: "owner",
              state: "yours",
              runs: [{ thread: "t2", action: "run-1", linkedAt: "2026-11-14T08:10:00Z" }],
            },
          ],
        }),
      ],
    },
    hid("H1"),
  );
  const [g] = decodeGoals(raw, hid("H1"));
  assert.ok(g, "owner-led workspace with lead: \"\" must not be dropped");
  assert.equal(g.id, "H1/goal_ws1");
  assert.equal(g.lead, "");
  assert.deepEqual(g.threads, []);
  assert.deepEqual(g.projects, ["H1/p_wm", "H1/p_bar"]);
  assert.equal(g.stackId, "H1/stk_1");
  assert.deepEqual(g.points[0].runs, [{ thread: "H1/t2", action: "run-1", linkedAt: "2026-11-14T08:10:00Z" }]);

  // 0-thread open workspace stays in working/waiting ("No threads yet"), never seen/finished.
  const row = goalRow(g, {});
  assert.deepEqual([row.attention.section, row.attention.state, row.attention.reason], ["working", "waiting", "No threads yet"]);

  // moveHostInStore moves projects[], stackId, and runs[].thread, and keeps lead: "".
  let s = applySnapshot(initialStore(), snapshot({ per: { [TH]: { capabilities: { workspaces: true } } } }), 0);
  assert.equal(s.hosts[TH].capabilities.workspaces, true);
  s = setGoals(s, TH, stampGoals([wire({ id: "goal_ws1", lead: "", threads: [], projects: ["p_wm"], stackId: "stk_1", points: [{ id: "p1", text: "x", by: "owner", state: "open", runs: [{ thread: "t2", action: "run-1", linkedAt: "2026-11-14T08:10:00Z" }] }] })], TH));
  const [moved] = moveHostInStore(s, TH, hid("NEW")).hosts[hid("NEW")].goals;
  assert.deepEqual([moved.id, moved.lead, moved.projects, moved.stackId, moved.points[0].runs[0].thread], ["NEW/goal_ws1", "", ["NEW/p_wm"], "NEW/stk_1", "NEW/t2"]);

  // Deep-link /?ws=<hostId>/<wsId> works on both desktop and phone, and push payload carries url.
  assert.deepEqual(parseUrl("?ws=H1/goal_ws1").screen, { name: "goal", id: "H1/goal_ws1" });
  assert.deepEqual(parseRoute("?ws=H1/goal_ws1"), { kind: "goal", id: "H1/goal_ws1" });
  const pl = parsePayload(JSON.stringify({ title: "Protocol v1", body: "Nothing moves", state: "blocked", host: "H1", url: "/?ws=H1/goal_ws1" }));
  const opts = notificationOptions(pl, 1000);
  assert.deepEqual(opts.data, { threadId: undefined, state: "blocked", url: "/?ws=H1/goal_ws1" });
  assert.equal(opts.tag, "/?ws=H1/goal_ws1");
});

// V0.workspace-deps-watch: stampGoals, decodeGoals, and moveHostInStore preserve and stamp deps[].
test("V0.workspace-deps-watch: stampGoals, decodeGoals, and moveHostInStore stamp deps[].from.thread and deps[].after.thread", () => {
  const raw = stampGoals(
    {
      goals: [
        wire({
          id: "goal_ws_deps",
          deps: [
            { from: { thread: "t2", change: "c_bar" }, after: { thread: "t1", change: "c_wm" } },
            { from: { thread: "", change: "bad" }, after: { thread: "t1", change: "c_wm" } },
          ],
        }),
      ],
    },
    hid("H1"),
  );
  const [g] = decodeGoals(raw, hid("H1"));
  assert.deepEqual(g.deps, [
    { from: { thread: "H1/t2", change: "c_bar" }, after: { thread: "H1/t1", change: "c_wm" } },
  ]);

  let s = applySnapshot(initialStore(), snapshot({}), 0);
  s = setGoals(s, TH, stampGoals([wire({ id: "goal_ws_deps", deps: [{ from: { thread: "t2", change: "c_bar" }, after: { thread: "t1", change: "c_wm" } }] })], TH));
  const [moved] = moveHostInStore(s, TH, hid("NEW")).hosts[hid("NEW")].goals;
  assert.deepEqual(moved.deps, [
    { from: { thread: "NEW/t2", change: "c_bar" }, after: { thread: "NEW/t1", change: "c_wm" } },
  ]);
});
