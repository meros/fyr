// Decision 0044 (Keeper): the return card on the row, the context order of Your move, the lane's proposals, the brief's
// timing and what an evidence chip opens.
import { test } from "node:test";
import assert from "node:assert/strict";
import { briefDue, byContext, cardParts, contextKeys, decisionLabel, proposalSteps, refTarget, rowDecision } from "../src/keeper.ts";
import { rowMeta } from "../src/rows.ts";
import { sections } from "../src/store.ts";
import type { KeeperCard } from "../src/types.ts";
import { TH, needsThread, thread } from "./helpers.ts";

const card = (extra: Partial<KeeperCard> = {}): KeeperCard => ({
  for: "done",
  run: 1,
  at: "2026-11-14T08:00:00Z",
  why: [{ text: "You asked for it.", kind: "inferred" }],
  did: [{ text: "#12: 3 of 3 checks green.", kind: "fact", refs: [{ kind: "pr", label: "#12", url: "https://github.com/acme/app/pull/12" }] }],
  decision: { text: "I suggest merging #12.", kind: "inferred", action: "merge", label: "Merge #12" },
  ...extra,
});

test("V0.keeper-return-cards (2): a fresh card's decision is the Your move row's second line", () => {
  const t = needsThread("t1", "blocked", "approve", { keeper: card(), attention: { state: "blocked", section: "needs", reason: "Fix: Merge", group: "approve", word: "Merge", subject: "Fix" } });
  assert.equal(rowDecision(t), "I suggest merging #12.");
  assert.equal(rowMeta(t), "Fix · I suggest merging #12.");
  // stale, dismissed, a question, or not in Your move: the row says what it said before
  assert.equal(rowDecision({ ...t, keeper: card({ stale: true }) }), "");
  assert.equal(rowDecision({ ...t, keeper: card({ dismissed: true }) }), "");
  assert.equal(rowDecision({ ...t, attention: { ...t.attention, group: "answer" } }), "");
  assert.equal(rowDecision(thread("t2", "done", "seen", { keeper: card() })), "");
});

test("a card's parts are in the design's order, empty ones left out", () => {
  assert.deepEqual(cardParts(card()).map((p) => p.key), ["why", "did"]);
  assert.deepEqual(cardParts(card({ means: [{ text: "x", kind: "fact" }], look: { text: "y", kind: "inferred" } })).map((p) => p.head), ["Why it exists", "What it did", "What it means for the rest", "Worth your eyes"]);
  assert.equal(decisionLabel({ text: "", kind: "fact", action: "retry" }), "Retry");
});

test("an evidence chip opens the exact thing", () => {
  assert.deepEqual(refTarget({ kind: "pr", label: "#12", url: "u" }, TH), { kind: "url", url: "u" });
  assert.deepEqual(refTarget({ kind: "diff", label: "a.go:4", path: "x/a.go", line: 4 }, TH), { kind: "file", path: "x/a.go", line: 4 });
  assert.deepEqual(refTarget({ kind: "thread", label: "T", thread: "t_9" }, TH), { kind: "thread", id: `${TH}/t_9` });
  assert.equal(refTarget({ kind: "pr", label: "#1" }, TH), null);
});

// A stack: B's change builds on A's; C is a child thread of B (its own context); D is alone.
function stack() {
  const ch = (id: string, after?: string[]) => [{ id, key: id, kind: "code", title: id, phase: "review" as const, phaseBy: "agent" as const, createdAt: "", updatedAt: "", ...(after ? { after } : {}) }];
  const a = needsThread("a", "blocked", "approve", { createdAt: "2026-11-14T08:00:00Z", changes: ch("c_a") });
  const d = needsThread("d", "blocked", "approve", { createdAt: "2026-11-14T08:01:00Z" });
  const b = needsThread("b", "blocked", "approve", { createdAt: "2026-11-14T08:02:00Z", changes: ch("c_b", ["c_a"]) });
  const c = needsThread("c", "failed", "unblock", { createdAt: "2026-11-14T08:03:00Z", parent: "b" });
  return { a, b, c, d };
}

test("V0.keeper-return-cards (3): a stack or a group is one context; a ↳ child is its own (V0.keeper-track-title)", () => {
  const { a, b, c, d } = stack();
  const k = contextKeys([d, c, b, a]);
  assert.equal(k.a, "a");
  assert.equal(k.b, "a");
  assert.equal(k.c, "c");
  assert.equal(k.d, "d");
  const g1 = needsThread("g1", "blocked", "approve", { createdAt: "2026-11-14T09:00:00Z", changes: [{ id: "x", key: "x", kind: "code", title: "x", phase: "review", phaseBy: "agent", group: "Release", createdAt: "", updatedAt: "" }] });
  const g2 = needsThread("g2", "blocked", "approve", { createdAt: "2026-11-14T09:01:00Z", changes: [{ id: "y", key: "y", kind: "code", title: "y", phase: "review", phaseBy: "agent", group: "Release", createdAt: "", updatedAt: "" }] });
  assert.equal(contextKeys([g2, g1]).g2, "g1");
});

test("V0.keeper-return-cards (3): one context's rows sit together; held, the order is arrival alone", () => {
  const { a, b, d } = stack();
  const at = { a: 1, d: 2, b: 3 } as Record<string, number>;
  const ctx = contextKeys([a, b, d]);
  assert.deepEqual(byContext([d, b, a], (t) => at[t.id], ctx, false).map((t) => t.id), ["a", "b", "d"]);
  assert.deepEqual(byContext([d, b, a], (t) => at[t.id], ctx, true).map((t) => t.id), ["a", "d", "b"]);
});

test("V0.keeper-return-cards (3): Your move groups keep their order, regrouped inside each", () => {
  const { a, b, c, d } = stack();
  const arrivals = { a: { key: "needs:1", at: 1 }, d: { key: "needs:1", at: 2 }, b: { key: "needs:1", at: 3 }, c: { key: "needs:2", at: 4 } };
  const all = { a, b, c, d };
  assert.deepEqual(sections(all, [], arrivals).needs.map((t) => t.id), ["a", "b", "d", "c"]);
  assert.deepEqual(sections(all, [], arrivals, true).needs.map((t) => t.id), ["a", "d", "b", "c"]);
});

test("V0.keeper-lane: Accept runs the owner's own commands; Keeper never merges", () => {
  const now = Date.parse("2026-11-14T08:00:00Z");
  assert.deepEqual(proposalSteps({ id: "p", action: "settle", threads: ["t1", "t2"], why: "" }, TH, now), [
    { kind: "thread", action: "thread.settle", id: `${TH}/t1` },
    { kind: "thread", action: "thread.settle", id: `${TH}/t2` },
  ]);
  assert.deepEqual(proposalSteps({ id: "p", action: "snooze", threads: ["t1"], why: "" }, TH, now), [{ kind: "thread", action: "thread.snooze", id: `${TH}/t1`, args: { until: "2026-11-14T12:00:00Z" } }]);
  assert.deepEqual(proposalSteps({ id: "p", action: "merge", threads: ["t1"], why: "" }, TH, now), [{ kind: "open", id: `${TH}/t1` }]);
  assert.deepEqual(proposalSteps({ id: "p", action: "nudge", threads: ["t1"], why: "", text: "rebase" }, TH, now), [{ kind: "thread", action: "thread.send", id: `${TH}/t1`, args: { text: "rebase" } }]);
  assert.deepEqual(proposalSteps({ id: "p", action: "plan", why: "", plan: [{ title: "Profile", prompt: "Profile the panel", cwd: "/w" }] }, TH, now), [{ kind: "create", args: { cwd: "/w", text: "Profile the panel", title: "Profile" } }]);
  assert.deepEqual(proposalSteps({ id: "p", action: "approve", threads: ["t1"], why: "" }, TH, now), []);
});

test("V0.keeper-brief: a brief is due on a return after 30 min, in the morning and at the end of the day", () => {
  const day = (h: number, m = 0) => new Date(2026, 10, 14, h, m).getTime();
  const iso = (n: number) => new Date(n).toISOString();
  assert.equal(briefDue(iso(day(10)), undefined, day(10, 20)), null);
  assert.equal(briefDue(iso(day(10)), undefined, day(10, 40)), "return");
  assert.equal(briefDue(iso(day(10)), iso(day(10, 41)), day(10, 45)), null);
  assert.equal(briefDue(iso(day(9) - 24 * 3600_000), undefined, day(9)), "morning");
  assert.equal(briefDue(iso(day(17)), iso(day(17, 50)), day(18, 5)), "wrap");
  assert.equal(briefDue(iso(day(18, 10)), iso(day(18, 6)), day(18, 20)), null);
});

// V0.keeper-now: the Now card merged over the hosts: threads become refs, projects merge by name, the anchor is the
// newest Mark seen; a picked project keeps only its own; the held line counts what differs.
import { filterNow, foldedLine, lanePairs, mergeNow, nowChanges, orderProjects, sinceWords } from "../src/keeper.ts";
import type { KeeperView } from "../src/keeper.ts";
import type { HostId } from "../src/hostid.ts";

const view = (extra: Partial<KeeperView>): KeeperView => ({ tracks: [], looseEnds: [], lane: [], grants: {}, budget: { day: "", used: {}, max: {} }, exceptions: [], projects: [], settle: [], ...extra });

test("V0.keeper-now: two hosts' views are one card", () => {
  const a = "AAAA" as HostId;
  const b = "BBBB" as HostId;
  const m = mergeNow([
    { host: a, view: view({ anchor: "2026-11-28T10:00:00Z", seenFront: "phone:x1", exceptions: [{ key: "k", kind: "not-live", title: "Merged 2 h ago, not live yet", text: "x", thread: "t_1", button: "Open thread", threads: ["t_1"], projectName: "Fyr" }], projects: [{ id: "p1", name: "Fyr", merged: [{ thread: "t_1", title: "One", at: "" }], notLive: [], goals: [] }] }) },
    { host: b, view: view({ anchor: "2026-11-28T12:00:00Z", seenFront: "computer:y2", projects: [{ id: "p9", name: "fyr", merged: [{ thread: "t_2", title: "Two", at: "" }], notLive: [], goals: [{ track: "tr_t_3", title: "Goal", stage: "building", threads: ["t_3", "t_4"], titles: { t_3: "Three", t_4: "Four" }, working: "t_4" }] }, { id: "p2", name: "Garden", merged: [], notLive: [], goals: [] }] }) },
  ]);
  assert.equal(m.anchor, "2026-11-28T12:00:00Z");
  assert.equal(m.front, "computer:y2");
  assert.equal(m.exceptions[0].thread, "AAAA/t_1");
  assert.equal(m.projects.length, 2);
  assert.deepEqual(m.projects[0].merged.map((x) => x.id), ["AAAA/t_1", "BBBB/t_2"]);
  assert.deepEqual(m.projects[0].goals[0].threads, [{ id: "BBBB/t_3", title: "Three" }, { id: "BBBB/t_4", title: "Four" }]);
  assert.equal(m.projects[0].goals[0].working, "BBBB/t_4");
  const f = filterNow(m, "Garden");
  assert.equal(f.exceptions.length, 0);
  assert.deepEqual(f.projects.map((p) => p.name), ["Garden"]);
  assert.deepEqual(orderProjects(m.projects, ["Garden", "Fyr"]).map((p) => p.name), ["Garden", "Fyr"]);
  assert.equal(foldedLine(m), "1 needs a look · 1 goal moving · 2 merged since " + new Date("2026-11-28T12:00:00Z").toTimeString().slice(0, 5));
  // The held line: an exception gone and a project's count changed are two changes.
  const next = { ...m, exceptions: [], projects: [{ ...m.projects[0], merged: m.projects[0].merged.slice(0, 1) }, m.projects[1]] };
  assert.equal(nowChanges(m, next), 2);
  assert.equal(nowChanges(m, m), 0);
});

test("V0.keeper-now: the header names when and on which front the owner looked", () => {
  const now = new Date(2026, 10, 28, 20, 30).getTime();
  const at = new Date(2026, 10, 28, 19, 5).toISOString();
  assert.equal(sinceWords(at, "phone:me", "phone:me", now), "since you looked 19:05 on this phone");
  assert.equal(sinceWords(at, "computer:x", "phone:me", now), "since you looked 19:05 on the computer");
  assert.equal(sinceWords(new Date(2026, 10, 27, 22, 10).toISOString(), "computer:x", "phone:me", now), "since you looked yesterday 22:10 on the computer");
  assert.equal(sinceWords(null, null, "phone:me", now), "the last day");
});

test("V0.keeper-now: Ask shows one answer; the lane is questions and their answers", () => {
  const q = (id: string) => ({ id, from: "owner" as const, text: id, at: "" });
  const a = (id: string) => ({ id, from: "keeper" as const, lines: [], at: "" });
  const pairs = lanePairs([q("q1"), a("a1"), q("q2"), q("q3"), a("a3")]);
  assert.deepEqual(pairs.map((x) => `${x.q.id}:${x.a?.id ?? ""}`), ["q1:a1", "q2:", "q3:a3"]);
});
