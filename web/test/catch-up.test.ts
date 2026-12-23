// V0.catch-up: what counts as changed since the owner last looked, what the block says, and when it goes by itself.
import { test } from "node:test";
import assert from "node:assert/strict";
import { catchUp, changeNews, goneByScroll, lastStep, lookedAt, lookedLabel, newMessages, type CatchUpInput } from "../src/features/inbox/catch-up.ts";
import type { Item } from "../src/features/thread/conversation.ts";
import type { Attention } from "../src/state/types/thread.ts";
import type { Change } from "../src/state/types/change.ts";

const T = Date.parse("2026-12-08T10:00:00Z");
const min = (m: number) => T + m * 60_000;
const iso = (ms: number) => new Date(ms).toISOString();

const own = (key: string, at: number, from?: string): Item => ({ kind: "user", key, text: "Go on.", images: 0, attachments: [], delivery: "read", pending: false, lastRead: false, at, ...(from ? { from } : {}) });
const says = (key: string, at: number, text = "Done.", quiet = false): Item => ({ kind: "assistant", key, text, at, ...(quiet ? { quiet } : {}) });
const tools = (key: string, at: number, label: string): Item => ({
  kind: "tools",
  key,
  at,
  calls: [{ id: key, name: "Bash", summary: "", isError: false, done: true, startedAt: at, durationMs: 1, label, description: "", input: {}, output: "", subMessages: 0, sub: [] }],
});
const card = (key: string, at: number): Item => ({ kind: "runcard", key, action: "run-1", at });
const effect = (key: string, at: number): Item => ({ kind: "effect", key, action: "change", ok: true, text: "", line: "", at });

const change = (over: Partial<Change> & { pr?: Change["pr"] }): Change => ({ id: "c", key: "c", kind: "code", title: "A change", phase: "review", phaseBy: "observed", createdAt: iso(min(-60)), ...over }) as Change;
const pr = (number: number, state: string, checks: string, extra: Record<string, unknown> = {}) => ({ url: `https://github.com/acme/web/pull/${number}`, number, state, checks, ...extra });

const calm: Attention = { state: "done", section: "seen" } as Attention;
const asking: Attention = { state: "blocked", section: "needs", reason: "Run: Make the old cluster read-only" } as Attention;
const input = (over: Partial<CatchUpInput>): CatchUpInput => ({ items: [], changes: [], attention: calm, docked: false, waitingCard: false, since: min(0), ...over });

test("V0.catch-up: the last look is the later of the host's seen mark and this front's leaving at the end", () => {
  assert.equal(lookedAt(iso(min(5)), min(3)), min(5));
  assert.equal(lookedAt(iso(min(5)), min(9)), min(9));
  assert.equal(lookedAt(null, min(9)), min(9));
  assert.equal(lookedAt(undefined, undefined), 0);
  assert.equal(lookedAt("not a time", undefined), 0);
});

test("V0.catch-up: new messages are what counts on the end arrow, after the look; the first is where you left off", () => {
  const items = [says("a", min(-5)), own("b", min(-4)), says("c", min(1)), tools("d", min(2), "Ran the tests"), says("q", min(3), "thinking", true), effect("e", min(4)), card("f", min(5)), own("g", min(6), "t_other"), says("h", min(7))];
  // c, f (a card), g (a message from another thread) and h count; tool calls, quiet text and effect lines do not.
  assert.deepEqual(newMessages(items, min(0)), { n: 4, from: "c" });
  assert.deepEqual(newMessages(items, min(10)), { n: 0, from: null });
  // An item without a time (built before times were kept) is never news.
  assert.deepEqual(newMessages([{ kind: "assistant", key: "x", text: "Hi" }], min(0)), { n: 0, from: null });
});

test("V0.catch-up: a merge, a new PR and CI that turned are news; a PR whose facts did not move is not", () => {
  const since = min(0);
  assert.deepEqual(changeNews([change({ pr: pr(1, "MERGED", "pass", { mergedAt: iso(min(3)) }) })], since), ["PR #1 merged"]);
  assert.deepEqual(changeNews([change({ pr: pr(1, "MERGED", "pass", { mergedAt: iso(min(-3)) }), touchedAt: iso(min(3)) })], since), [], "merged before the look");
  assert.deepEqual(changeNews([change({ pr: pr(1, "MERGED", "pass"), touchedAt: iso(min(3)) })], since), ["PR #1 merged"], "no merge time: when the change moved");
  assert.deepEqual(changeNews([change({ pr: pr(2, "OPEN", "pending"), createdAt: iso(min(2)) })], since), ["New PR #2"]);
  assert.deepEqual(changeNews([change({ pr: pr(2, "OPEN", "fail"), createdAt: iso(min(2)) })], since), ["New PR #2, CI failing"]);
  assert.deepEqual(changeNews([change({ pr: pr(3, "OPEN", "fail"), touchedAt: iso(min(2)) })], since), ["CI failing on #3"]);
  assert.deepEqual(changeNews([change({ pr: pr(3, "OPEN", "pass"), touchedAt: iso(min(2)) })], since), ["CI passing on #3"]);
  assert.deepEqual(changeNews([change({ pr: pr(3, "OPEN", "pending"), touchedAt: iso(min(2)) })], since), [], "pending is not an outcome");
  assert.deepEqual(changeNews([change({ pr: pr(3, "OPEN", "fail"), touchedAt: iso(min(-2)) })], since), [], "red before the look");
  assert.deepEqual(changeNews([change({ pr: pr(3, "OPEN", "fail") })], since), [], "never moved");
  assert.deepEqual(changeNews([change({ pr: pr(4, "CLOSED", "fail"), touchedAt: iso(min(2)) })], since), []);
  assert.deepEqual(changeNews([change({ pr: pr(5, "MERGED", "pass", { mergedAt: iso(min(3)) }), dismissed: true })], since), [], "the owner dismissed it");
  assert.deepEqual(changeNews([change({ touchedAt: iso(min(2)) })], since), [], "no PR");
});

test("V0.catch-up: the last step is the agent's last text as one plain line, or its last tool call when that came after", () => {
  assert.equal(lastStep([says("a", 1, "## Plan\n\nMore"), own("b", 2)]), "Plan");
  assert.equal(lastStep([says("a", 1, "**Pushed** the `fix` to #851.")]), "Pushed the fix to #851.");
  assert.equal(lastStep([says("a", 1, "```\ncode\n```")]), "code");
  assert.equal(lastStep([says("a", 1, "Checking."), tools("b", 2, "Ran the tests")]), "Ran the tests");
  assert.equal(lastStep([says("a", 1, "Checking."), says("b", 2, "hmm", true)]), "Checking.");
  assert.equal(lastStep([own("a", 1)]), null);
  assert.equal(lastStep([says("a", 1, "x".repeat(300))])?.length, 120);
});

test("V0.catch-up: no block without a look to compare with, or when nothing changed", () => {
  const items = [says("a", min(-5)), says("b", min(2))];
  assert.equal(catchUp(input({ items, since: 0 })), null);
  assert.equal(catchUp(input({ items: [says("a", min(-5))] })), null);
  // What it asks alone is not news: it is in the thread whenever the owner opens it.
  assert.equal(catchUp(input({ items: [says("a", min(-5))], attention: asking, docked: true })), null);
});

test("V0.catch-up: the block says what it asks and where, the last step, the news, and where you left off", () => {
  const items = [says("a", min(-5)), says("b", min(2), "Opened #851."), card("c", min(3)), says("d", min(4), "Waiting for CI.")];
  const changes = [change({ pr: pr(848, "MERGED", "pass", { mergedAt: iso(min(1)) }) })];
  assert.deepEqual(catchUp(input({ items, changes, attention: asking, docked: true })), {
    asks: "Run: Make the old cluster read-only",
    where: "dock",
    last: "Waiting for CI.",
    changed: ["3 new messages", "PR #848 merged"],
    from: "b",
  });
  const inConv = catchUp(input({ items, attention: asking, waitingCard: true }));
  assert.equal(inConv?.where, "conversation");
  assert.equal(catchUp(input({ items, attention: { ...asking, reason: "" } }))?.asks, "Your move");
  const quiet = catchUp(input({ items }));
  assert.equal(quiet?.asks, null);
  assert.equal(quiet?.where, null);
  // Only a change moved: no jump, the news alone.
  const onlyCi = catchUp(input({ items: [says("a", min(-5))], changes: [change({ pr: pr(9, "OPEN", "fail"), touchedAt: iso(min(1)) })] }));
  assert.deepEqual(onlyCi?.changed, ["CI failing on #9"]);
  assert.equal(onlyCi?.from, null);
  assert.equal(catchUp(input({ items: [says("a", min(1))] }))?.changed[0], "1 new message");
});

test("V0.catch-up: the owner's own message is a look; one from another thread is not", () => {
  const items = [says("a", min(1)), own("b", min(2)), says("c", min(3))];
  assert.deepEqual(catchUp(input({ items }))?.changed, ["1 new message"]);
  assert.equal(catchUp(input({ items }))?.from, "c");
  assert.equal(catchUp(input({ items: [says("a", min(1)), own("b", min(2))] })), null, "they wrote last: nothing new");
  assert.equal(catchUp(input({ items: [says("a", min(1)), own("b", min(2), "view"), says("c", min(3))] }))?.from, "c", "the live view is the owner too");
  assert.equal(catchUp(input({ items: [says("a", min(1)), own("b", min(2), "t_other")] }))?.changed[0], "2 new messages");
});

test("V0.catch-up: the block goes once the owner read through the news or scrolled past where it starts", () => {
  // At the end on opening: stays.
  assert.equal(goneByScroll({ atEnd: true, wasAway: false, viewTop: 900, fromTop: 400 }), null);
  // Scrolling up, the first new message still above the view: stays.
  assert.equal(goneByScroll({ atEnd: false, wasAway: true, viewTop: 600, fromTop: 400 }), null);
  // Up to it or past it: gone.
  assert.equal(goneByScroll({ atEnd: false, wasAway: true, viewTop: 388, fromTop: 400 }), "passed");
  assert.equal(goneByScroll({ atEnd: false, wasAway: true, viewTop: 100, fromTop: 400 }), "passed");
  // Back at the end after leaving it: read.
  assert.equal(goneByScroll({ atEnd: true, wasAway: true, viewTop: 900, fromTop: 400 }), "read");
  // Nothing to scroll to (only a change moved): it goes when they come back to the end.
  assert.equal(goneByScroll({ atEnd: false, wasAway: true, viewTop: 0, fromTop: null }), null);
});

test("V0.catch-up: the heading says how long ago under a day, the day and time after", () => {
  assert.equal(lookedLabel(min(0), min(38)), "38 min ago");
  assert.equal(lookedLabel(min(0), min(120)), "2 h ago");
  assert.match(lookedLabel(min(0), min(60 * 30)), /\d\d:\d\d/);
});
