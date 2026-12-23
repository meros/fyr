import { test } from "node:test";
import assert from "node:assert/strict";
import { HOME_LOOK_DEFAULT_MS, HOME_LOOK_MAX_MS, clearLine, homeLog, homeMode, homeMoves, homeNeeds, homeRunning, lookWindow, nextWake, offLine, partlyDown, runningLine } from "../src/features/inbox/home.ts";
import { homeUrl } from "../src/app/desk-history.ts";
import { parseUrl, urlFor } from "../src/app/nav.ts";
import type { Change, Offer } from "../src/state/types/change.ts";
import { needsThread, thread } from "./helpers.ts";

const at = (m: number) => new Date(Date.UTC(2026, 10, 19, 9, m)).toISOString();
const merge: Offer = { id: "fyr.merge", label: "Merge", run: "fyr", effect: "pr.merge", by: "observed", digest: "d1" } as Offer;
const ch = (p: Partial<Change>): Change => ({ id: "c", key: "k", kind: "code", title: "x", phase: "review", phaseBy: "agent", createdAt: at(0), updatedAt: at(0), ...p });

test("V0.status-home, V0.settle-subgroup: Your move keeps the inbox's groups, Answer before Approve before Unblock before Settle, then the newest", () => {
  const ask = needsThread("ask", "asking", "answer", { decisions: [{ id: "d", kind: "ask", questions: [{ question: "Which?", options: [] }] }], activityAt: at(1) });
  const fail = needsThread("fail", "failed", "unblock", { failure: { class: "x", message: "boom" }, activityAt: at(9) });
  const old = needsThread("fail-old", "failed", "unblock", { failure: { class: "x", message: "boom" }, activityAt: at(2) });
  const settle = needsThread("settle", "blocked", "settle", { settleAsk: { at: at(10), why: "PR merged" }, activityAt: at(10) });
  const work = thread("work", "working", "working");
  assert.deepEqual(homeNeeds([settle, fail, work, old, ask, ask]).map((t) => t.id), ["ask", "fail", "fail-old", "settle"]);
});

test("V0.home-next-decision: each move names its state, its reason without the echo, and the thread's verb", () => {
  const ready = needsThread("ready", "blocked", "approve", {
    changes: [ch({ id: "c1", ready: "Merge", pr: { url: "https://github.com/o/r/pull/7", number: 7, head: "abc1234", state: "OPEN" }, offers: [merge], need: { cause: "ready", head: "abc1234" } })],
  });
  const ask = needsThread("ask", "asking", "answer", { decisions: [{ id: "d", kind: "ask", questions: [{ question: "Which?", options: [] }] }] });
  const broke = needsThread("broke", "failed", "unblock", { failure: { class: "x", message: "boom" } });
  const [m1, m2, m3] = homeMoves([ready, ask, broke]);
  assert.equal(m1.verb, "Review", "a merge is read in its thread before it is pressed");
  assert.equal(m2.verb, "Answer");
  assert.equal(m2.state, "1 question");
  assert.equal(m2.meta, "Which?");
  assert.equal(m3.verb, "Open");
  assert.equal(m3.state, "Failed");
  assert.equal(m3.meta, "The run failed", "V0.error-voice: what happened, not the raw text");
});

test("V0.status-home: what moves: working threads, running ones first and the longest running first", () => {
  const a = thread("a", "working", "working", { running: true, runStartedAt: at(5), activity: "Running tests" });
  const b = thread("b", "working", "working", { running: true, runStartedAt: at(1) });
  const ci = thread("ci", "working", "working", { attention: { state: "working", section: "working", reason: "Waiting for CI" } });
  const seen = thread("s", "seen", "seen");
  assert.deepEqual(homeRunning([ci, a, seen, b]).map((t) => t.id), ["b", "a", "ci"]);
  assert.equal(runningLine(a), "Running tests");
  assert.equal(runningLine(ci), "Waiting for CI");
});

test("V0.status-home: Since you looked: merged changes, settles and failures after the last look, newest first", () => {
  const since = Date.parse(at(10));
  const t = thread("t", "settled", "settled", {
    title: "Search",
    settledAt: at(30),
    changes: [ch({ id: "c1", title: "fast search", pr: { url: "u", number: 9 }, done: { at: at(20), by: "observed", reason: "merged" } }), ch({ id: "c2", title: "old", done: { at: at(5), by: "observed", reason: "merged" } })],
  });
  const f = thread("f", "failed", "needs", { title: "Build", failure: { class: "x", message: "exit 1", at: at(25) } });
  const arch = thread("z", "archived", "archived", { archivedAt: at(40), settledAt: at(40) });
  const log = homeLog({ t, f, z: arch }, [], since, Date.parse(at(40)));
  assert.deepEqual(
    log.map((e) => [e.word, e.text]),
    [
      ["Settled", "Search"],
      ["Failed", "Build: exit 1"],
      ["Merged", "#9 fast search"],
    ],
  );
});

test("V0.status-home: the window starts at the last look, a day without one, a week at most", () => {
  const now = Date.parse(at(0));
  assert.equal(lookWindow(null, now), now - HOME_LOOK_DEFAULT_MS);
  assert.equal(lookWindow(now - 3600_000, now), now - 3600_000);
  assert.equal(lookWindow(now - 30 * 86400_000, now), now - HOME_LOOK_MAX_MS);
  assert.equal(lookWindow(now + 1000, now), now - HOME_LOOK_DEFAULT_MS, "a clock from the future is no look");
});

test("V0.home-next-decision: the screen leads with unreachable before anything else, then Your move, then all clear", () => {
  const up = { online: true };
  const down = { online: false };
  assert.equal(homeMode({ conn: "live", hosts: [up], needs: 2 }), "next");
  assert.equal(homeMode({ conn: "live", hosts: [], needs: 0 }), "clear");
  assert.equal(homeMode({ conn: "live", hosts: [up, down], needs: 0 }), "clear", "one host down of two is a line, not the screen");
  assert.equal(homeMode({ conn: "live", hosts: [down], needs: 0 }), "off", "no host answers: never all clear");
  assert.equal(homeMode({ conn: "offline", hosts: [up], needs: 3 }), "off", "the last copy's asks are not today's");
});

test("V0.home-next-decision: the all-clear line counts what moves and names the next wake-up", () => {
  assert.equal(clearLine(0, null), "Nothing moving");
  assert.equal(clearLine(1, null), "1 agent moving");
  assert.equal(clearLine(3, "wakes 18:54"), "3 agents moving · next wakes 18:54");
  const now = Date.parse(at(0));
  const soon = thread("soon", "waiting", "working", { wakes: [{ rule: "r1", at: at(30) }] });
  const later = thread("later", "waiting", "working", { wakes: [{ rule: "r2", at: at(50) }] });
  const past = thread("past", "waiting", "working", { wakes: [{ rule: "r3", at: new Date(now - 60_000).toISOString() }] });
  const w = nextWake([later, past, soon, thread("none", "working", "working")], now);
  assert.equal(w?.thread.id, "soon");
  assert.match(w!.text, /^wakes \d\d:\d\d$/);
  assert.equal(nextWake([past], now), null);
});

test("V0.home-next-decision: unreachable says who and since when; one host down of several is a line", () => {
  assert.match(offLine({ conn: "offline", hosts: [] }), /^This browser has no answer from Fyr\./);
  assert.match(offLine({ conn: "live", hosts: [{ name: "desk", online: false, since: at(7) }] }), /^Your host has not answered since \d\d:\d\d\. /);
  assert.match(offLine({ conn: "live", hosts: [{ name: "desk", online: false }, { name: "host-b", online: false }] }), /^desk, host-b have not answered\. /);
  assert.deepEqual(partlyDown([{ name: "desk", online: true }, { name: "host-b", online: false }]), ["host-b unreachable"]);
  assert.deepEqual(partlyDown([{ name: "desk", online: false }]), [], "all down is the whole screen");
});

test("V0.status-home: closing the thread drops open and tab from the URL and keeps the rest", () => {
  assert.equal(homeUrl("?open=h/t1&tab=pr&mock=1"), "/?mock=1");
  assert.equal(homeUrl("?open=t1"), "/");
});

test("V0.status-home: the phone's Status screen has its own URL", () => {
  assert.equal(urlFor({ screen: { name: "status" }, sheet: null }), "/?status");
  assert.deepEqual(parseUrl("?status"), { screen: { name: "status" }, sheet: null });
});

test("V0.day-chart: the day counts open changes from midnight: one carried over, one opened and merged, one still open", async () => {
  const { homeDay, openAt, hourTicks } = await import("../src/features/inbox/home.ts");
  const now = new Date(2026, 10, 19, 15, 0).getTime();
  const h = (n: number) => new Date(2026, 10, 19, n, 0).toISOString();
  const t = thread("t", "working", "working", {
    createdAt: h(9),
    changes: [
      ch({ id: "old", title: "old", createdAt: "2026-11-18T10:00:00Z", done: { at: h(11), by: "observed", reason: "merged" }, pr: { url: "u", number: 4 } }),
      ch({ id: "new", title: "new", createdAt: h(10) }),
      ch({ id: "gone", title: "gone", createdAt: "2026-11-17T10:00:00Z", done: { at: "2026-11-17T12:00:00Z", by: "owner", reason: "done" } }),
    ],
  });
  const d = homeDay({ t }, [], now);
  assert.deepEqual(d.steps.map((s) => s.open), [1, 2, 1]);
  assert.equal(d.opened, 1);
  assert.equal(d.finished, 1);
  assert.equal(d.open, 1);
  assert.equal(d.peak, 2);
  assert.equal(d.started, 1);
  assert.deepEqual(d.merges.map((m) => m.text), ["#4 old"]);
  assert.equal(openAt(d, Date.parse(h(10)) + 1), 2);
  assert.equal(hourTicks(d.from, now).length, 4); // 15 h: every 3 h, 03 to 12
});

test("V0.day-chart-settled: a change of a settled thread stops counting as open at the settle", async () => {
  const { homeDay } = await import("../src/features/inbox/home.ts");
  const now = new Date(2026, 10, 19, 15, 0).getTime();
  const h = (n: number) => new Date(2026, 10, 19, n, 0).toISOString();
  const today = thread("a", "settled", "settled", { createdAt: h(9), settledAt: h(12), changes: [ch({ id: "x", title: "x", createdAt: h(10) })] });
  const before = thread("b", "settled", "settled", { createdAt: "2026-11-17T10:00:00Z", settledAt: "2026-11-18T10:00:00Z", changes: [ch({ id: "y", title: "y", createdAt: "2026-11-17T10:00:00Z" })] });
  const d = homeDay({ a: today, b: before }, [], now);
  assert.deepEqual(d.steps.map((s) => s.open), [0, 1, 0]);
  assert.equal(d.open, 0);
  assert.equal(d.finished, 0); // put away, not finished
});
