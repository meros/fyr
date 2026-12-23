// V0.round (decision 0050): the Round over Your move.
import { test } from "node:test";
import assert from "node:assert/strict";
import { decodeRound, goOn, leaveBatch, leftOut, roundBatch, notNow, roundAnswered, roundCard, roundKey, roundLeft, roundOrder, roundRefused, roundSent, startRound, syncRound, type Round } from "../src/features/round/round.ts";
import { screenForRoute } from "../src/app/desk-history.ts";
import { backTarget, INBOX, initialEntries, parseUrl, routeOfPhoneScreen, urlFor } from "../src/app/nav.ts";
import { isAppRoute, parseRoute, routesEqual, routeUrl } from "../src/app/route.ts";
import type { Change } from "../src/state/types/change.ts";
import type { Thread, ThreadDTO } from "../src/state/types/thread.ts";
import { needsThread, thread } from "./helpers.ts";

const at = (m: number) => new Date(Date.UTC(2026, 10, 19, 9, m)).toISOString();
const ask = (id: string, m: number, project = "acme/web", d = `d-${id}`, extra: Partial<ThreadDTO> = {}): Thread =>
  needsThread(id, "asking", "answer", { project, activityAt: at(m), decisions: [{ id: d, kind: "ask", questions: [{ question: "Which?", options: [{ label: "A" }] }] }], ...extra });
const change = (head: string, p: Partial<Change> = {}): Change => ({ id: "c1", key: "k", kind: "code", title: "x", phase: "review", phaseBy: "agent", createdAt: at(0), updatedAt: at(0), need: { cause: "ready", head }, ...p });
const ready = (head: string) => needsThread("ready", "blocked", "approve", { attention: { state: "blocked", section: "needs", reason: "Merge: x", group: "approve", word: "Merge" }, changes: [change(head)] });
const key = (t: Thread) => roundCard(t)!.key;
const keys = (ts: Thread[]) => new Set(ts.map(key));
const viewed = (r: Round) => r.items.find((i) => i.key === r.at)?.thread ?? null;
const order = (r: Round) => r.items.map((i) => i.thread);

test("V0.round (3): every kind of Your move row has a card, known by the record behind it", () => {
  const run = needsThread("run", "blocked", "approve", {
    attention: { state: "blocked", section: "needs", reason: "Run: x", group: "approve", word: "Run" },
    offers: [{ id: "r1", label: "Run", run: "script", request: true, command: "make", by: "agent", digest: "x" }] as ThreadDTO["offers"],
  });
  const merge = needsThread("m", "asking", "approve", { decisions: [{ id: "dm", kind: "effect", effect: { action: "pr.merge", args: {} } }] });
  const kind = (t: Thread) => roundCard(t)?.kind;
  assert.equal(kind(ask("a", 1)), "decision");
  assert.equal(kind(merge), "decision");
  assert.equal(kind(run), "run");
  assert.equal(kind(ready("abc")), "merge");
  assert.equal(kind(needsThread("f", "failed", "unblock", { failure: { class: "api", message: "boom", at: at(2) } })), "failed");
  assert.equal(kind(needsThread("s", "blocked", "settle", { settleAsk: { at: at(3), why: "PR merged" } })), "settle");
  assert.equal(kind(needsThread("b", "blocked", "unblock")), "blocked", "what cannot be answered in place still has a card");
  assert.equal(roundCard(thread("w", "working", "working")), null);
  assert.notEqual(key(ready("abc")), key(ready("def")), "a new head is another card: a press never merges a head the owner has not seen");
  assert.equal(kind(needsThread("x", "blocked", "approve", { changes: [change("abc", { need: { cause: "failure", text: "deploy" } })] })), "blocked");
});

test("V0.round (2): the order keeps a project together, else Your move's own order", () => {
  const list = [ask("w1", 9), ask("o1", 8, "acme/ops"), ask("w2", 7), ask("o2", 6, "acme/ops")];
  assert.deepEqual(roundOrder(list).map((t) => t.id), ["w1", "w2", "o1", "o2"]);
  const r = startRound(list);
  assert.equal(viewed(r), "w1");
  assert.equal(roundLeft(r), 4);
});

test("V0.round (2), SPEC U26: what arrives goes last and never replaces or moves the card in view", () => {
  const a = ask("a", 5);
  const b = ask("b", 4, "acme/ops");
  const r = startRound([a, b]);
  const now = [ask("new", 59), a, b]; // the newest, and in the first project
  const next = syncRound(r, keys(now), now, true);
  assert.deepEqual(order(next), ["a", "b", "new"]);
  assert.equal(viewed(next), "a");
  assert.equal(syncRound(next, keys(now), now, true), next, "no news: the same round");
  // At the end an arrival waits there; it does not open by itself.
  const end = { ...r, items: r.items.map((i) => ({ ...i, done: true })), at: null };
  const late = syncRound(end, keys(now), now, true);
  assert.equal(late.at, null);
  assert.equal(roundLeft(late), 1);
  assert.equal(viewed(goOn(late)), "new");
});

test("V0.round (9): a card answered elsewhere stays while the owner looks at it, and is gone when they come back", () => {
  const a = ask("a", 5);
  const b = ask("b", 4);
  const c = ask("c", 3);
  const r = startRound([a, b, c]);
  const looked = syncRound(r, keys([c]), [c], true);
  assert.equal(viewed(looked), "a", "the card in view stays");
  assert.equal(roundLeft(looked), 2, "b, not in view, is done");
  assert.equal(viewed(notNow(looked, new Set([looked.at!]))), "c");
  assert.equal(roundLeft(notNow(looked, new Set([looked.at!]))), 1, "what is gone is not put off");
  assert.equal(viewed(syncRound(r, keys([c]), [c], false)), "c", "back from the thread, where it was answered");
});

test("V0.round (5): Not now goes last, changes nothing else, and the round still ends", () => {
  const list = [ask("a", 5), ask("b", 4)];
  let r = notNow(startRound(list));
  assert.deepEqual(order(r), ["b", "a"]);
  assert.equal(viewed(r), "b");
  r = notNow(notNow(notNow(r))); // b, a and b once more
  assert.equal(r.at, null, "put off twice, they wait at the end");
  assert.equal(roundLeft(r), 2);
  assert.ok(viewed(goOn(r)), "Go on takes them up again");
  const one = notNow(startRound([list[0]]));
  assert.equal(one.at, null, "the only card left does not come straight back");
  assert.equal(roundLeft(one), 1);
});

test("V0.round (8): an answer moves on when the host took it; refused it stays; undone it comes back last", () => {
  const a = ask("a", 5);
  const b = ask("b", 4);
  const r = startRound([a, b]);
  const sent = roundSent(r, key(a));
  assert.equal(viewed(sent), "a");
  assert.equal(viewed(roundRefused(sent, key(a))), "a");
  assert.equal(roundLeft(roundRefused(sent, key(a))), 2);
  // The host's event may come before its reply, or after it.
  const gone = syncRound(sent, keys([b]), [b], true);
  assert.equal(viewed(gone), "b");
  assert.equal(viewed(roundAnswered(gone, key(a))), "b", "the reply after it moves nothing more");
  const took = roundAnswered(sent, key(a));
  assert.equal(viewed(took), "b");
  assert.equal(roundLeft(syncRound(took, keys([a, b]), [a, b], true)), 1, "the host's list still has it for a moment");
  const undone = syncRound(gone, keys([a, b]), [a, b], true);
  assert.deepEqual(order(undone), ["b", "a"]);
  assert.equal(roundLeft(undone), 2);
  assert.equal(viewed(undone), "b");
});

test("V0.round (6): the keys: an answer only on a card that has shown, never from a held key, and no list key acts", () => {
  const on = { card: true, ready: true, questions: 0 };
  assert.deepEqual(roundKey({ key: "1" }, on), { do: "press", n: "1" });
  assert.deepEqual(roundKey({ key: "1" }, { ...on, ready: false }), { do: "none" }, "just appeared under the owner's hands");
  assert.deepEqual(roundKey({ key: "1", repeat: true }, on), { do: "none" });
  assert.deepEqual(roundKey({ key: "s" }, { ...on, ready: false }), { do: "later" });
  assert.deepEqual(roundKey({ key: "s", repeat: true }, on), { do: "none" });
  assert.deepEqual(roundKey({ key: "t" }, on), { do: "thread" });
  assert.deepEqual(roundKey({ key: "Escape" }, on), { do: "back" });
  for (const k of ["e", "E", "#", "u", "r", "x", "p", "j", "k", "n", "Enter", "a"]) assert.deepEqual(roundKey({ key: k }, on), { do: "none" }, k);
  for (const k of ["c", "g", "/", "?", "\\", "Tab"]) assert.deepEqual(roundKey({ key: k }, on), { do: "pass" }, k);
  assert.deepEqual(roundKey({ key: "Enter" }, { ...on, questions: 1 }), { do: "ask" });
  assert.deepEqual(roundKey({ key: "Escape", shift: true }, { ...on, questions: 1 }), { do: "ask" });
  assert.deepEqual(roundKey({ key: "Tab" }, { ...on, questions: 2 }), { do: "ask" });
  assert.deepEqual(roundKey({ key: "1" }, { card: false, ready: true, questions: 0 }), { do: "none" });
});

test("V0.round: a reload keeps the round; a broken one is dropped", () => {
  const r = roundSent(notNow(startRound([ask("a", 5), ask("b", 4)])), "x");
  assert.deepEqual(decodeRound(JSON.parse(JSON.stringify(r))), { ...r, sent: [] });
  for (const bad of [null, 1, {}, { items: [{}] }]) assert.equal(decodeRound(bad), undefined);
});

test("V0.round (1): ?round is a route on both fronts", () => {
  assert.deepEqual(parseRoute("?mock=1&round"), { kind: "round" });
  assert.equal(routeUrl({ kind: "round" }, "?mock=1&open=t1"), "/?mock=1&round");
  assert.ok(isAppRoute({ kind: "round" }) && routesEqual({ kind: "round" }, { kind: "round" }));
  assert.deepEqual(screenForRoute({ kind: "round" }), { name: "round" });
  assert.deepEqual(parseUrl("?round").screen, { name: "round" });
  assert.equal(urlFor({ screen: { name: "round" }, sheet: null }, "?mock=1"), "/?mock=1&round");
  assert.deepEqual(routeOfPhoneScreen({ name: "round" }), { kind: "round" });
  assert.deepEqual(backTarget({ screen: { name: "round" }, sheet: null }), INBOX);
  assert.equal(initialEntries("?round").length, 2, "Back from a link goes to the inbox");
});

const low = (id: string, m: number, project = "acme/web", p: { risk?: string; args?: Record<string, unknown>; facts?: object; d?: string } = {}): Thread =>
  needsThread(id, "asking", "approve", {
    project,
    activityAt: at(m),
    decisions: [{ id: p.d ?? `d-${id}`, kind: "effect", effect: { action: "pr.merge", args: { pr: `https://github.com/acme/web/pull/${m}`, head: "abc", ...p.args }, brief: { what: "x", risk: p.risk ?? "low" }, facts: { files: 1, additions: 1, deletions: 0, ...p.facts } } }],
  } as Partial<ThreadDTO>);
const batch = (r: Round) => roundBatch(r).map((i) => i.thread);

test("V0.round-merges (1): low-risk merges of one project stand on one card; every other merge stands alone", () => {
  const list = [low("a", 9), low("h", 8, "acme/web", { risk: "medium" }), low("b", 7), low("o", 6, "acme/ops"), low("s", 4, "acme/web", { args: { sensitive: "promotes" } }), low("f", 3, "acme/web", { facts: { sensitive: ["x.yml"] } })];
  const r = startRound(list);
  assert.deepEqual(order(r), ["a", "b", "h", "s", "f", "o"], "they come where the first of them was");
  assert.deepEqual(batch(r), ["a", "b"]);
  assert.deepEqual(batch(startRound([low("a", 9), low("o", 6, "acme/ops")])), [], "one of a project is a card of its own");
  assert.equal(roundLeft(r), 6, "each merge counts");
});

test("V0.round-merges (2): each lands by itself; what the host refused and what was left out come back alone", () => {
  const all = [low("a", 9), low("b", 8), low("c", 7), low("d", 6), needsThread("q", "blocked", "unblock", { project: "acme/web", activityAt: at(1) })];
  let r = startRound(all);
  const k = Object.fromEntries(r.items.map((i) => [i.thread, i.key]));
  r = leftOut(r, k.c, true);
  for (const x of ["a", "b", "d"]) r = roundSent(r, k[x]);
  // a lands while b is refused: the card stands until every answer is back.
  r = syncRound(r, keys(all.slice(1)), all.slice(1), true);
  assert.deepEqual(batch(r), ["a", "b", "c", "d"], "what is on its way stays listed");
  r = roundAnswered(r, k.d);
  r = leaveBatch(r, [k.a, k.d]);
  assert.deepEqual(batch(r), []);
  assert.equal(viewed(r), "b");
  assert.deepEqual(r.sent, []);
  assert.equal(roundLeft(r), 3);
  assert.equal(viewed(roundAnswered(r, k.b)), "c");
  // All taken: on to the next card.
  const two = startRound([low("a", 9), low("b", 8), needsThread("q", "blocked", "unblock", { project: "acme/web", activityAt: at(1) })]);
  assert.equal(viewed(leaveBatch(two, [k.a, k.b])), "q");
});

test("V0.round-merges (3), SPEC U26: an arrival never joins the card in view, and one answered elsewhere stays listed", () => {
  const a = low("a", 9);
  const b = low("b", 8);
  const r = startRound([a, b]);
  const c = low("c", 59);
  const next = syncRound(r, keys([a, b, c]), [c, a, b], true);
  assert.deepEqual(batch(next), ["a", "b"]);
  const gone = syncRound(next, keys([b, c]), [b, c], true);
  assert.deepEqual(batch(gone), ["a", "b"]);
  assert.equal(viewed(syncRound(next, keys([b, c]), [b, c], false)), "b");
  assert.deepEqual(batch(syncRound(next, keys([b, c]), [b, c], false)), [], "one left is an ordinary card");
});

test("V0.round-merges (4): Not now puts them last together; One at a time takes them apart", () => {
  const r = startRound([low("a", 9), low("b", 8), needsThread("q", "blocked", "unblock", { project: "acme/web", activityAt: at(1) })]);
  const put = notNow(r);
  assert.equal(viewed(put), "q");
  assert.deepEqual(order(put), ["q", "a", "b"]);
  assert.deepEqual(batch(notNow(put)), ["a", "b"]);
  const only = notNow(startRound([low("a", 9), low("b", 8)]));
  assert.equal(only.at, null, "nothing else to ask: the end");
  assert.deepEqual(batch(goOn(only)), ["a", "b"]);
  const apart = leaveBatch(r, []);
  assert.equal(viewed(apart), "a");
  assert.equal(viewed(notNow(apart)), "b");
  assert.deepEqual(batch(decodeRound(JSON.parse(JSON.stringify(leftOut(r, r.at!, true))))!), ["a", "b"], "a reload keeps the card");
  assert.equal(decodeRound(JSON.parse(JSON.stringify(leftOut(r, r.at!, true))))!.items[0].out, true);
});
