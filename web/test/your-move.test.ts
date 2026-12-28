// SPEC V0.your-move: the inbox says whose move it is.
import { test } from "node:test";
import assert from "node:assert/strict";
import { SECTIONS, sections } from "../src/features/inbox/inbox-order.ts";
import { needsGroup, needsHeads } from "../src/features/inbox/rows.ts";
import type { Change } from "../src/state/types/change.ts";
import type { Decision, NeedsCode, Thread } from "../src/state/types/thread.ts";
import { thread } from "./helpers.ts";

const ask = { id: "q", kind: "ask" } as Decision;
const approval = { id: "a", kind: "approval" } as Decision;
const merge = { id: "m", kind: "effect", effect: { action: "pr.merge", args: {} } } as Decision;
const blocked = (id: string, reason: string, extra: Partial<Thread> = {}) => thread(id, "blocked", "needs", { attention: { state: "blocked", section: "needs", reason }, ...extra });
const need = (cause: string, muted = false) => ({ need: { cause, muted } }) as unknown as Change;

test("V0.your-move, V0.ux-inbox-vocabulary-queue: the linear sections in visual = g1–g6 order", () => {
  assert.deepEqual(SECTIONS.map((s) => s.label), ["Your move", "Workspaces", "Stopped", "Finished", "Moving without you", "Snoozed", "Settled"]);
});

test("V0.row-group-code: a row lands in the group the host's code names, whatever its reason says", () => {
  const coded = (id: string, group: NeedsCode, reason: string) => thread(id, "blocked", "needs", { attention: { state: "blocked", section: "needs", reason, group } });
  assert.equal(needsGroup(thread("a", "asking", "needs", { attention: { state: "asking", section: "needs", group: "answer" }, decisions: [merge, ask] })), "answer");
  assert.equal(needsGroup(thread("c", "asking", "needs", { attention: { state: "asking", section: "needs", group: "approve" }, decisions: [approval] })), "approve");
  assert.equal(needsGroup(coded("e", "approve", "Fix: Merge")), "approve");
  assert.equal(needsGroup(coded("f", "approve", "Execute: rebuild")), "approve", "a reworded run request stays in Approve");
  assert.equal(needsGroup(coded("g", "unblock", "Run: looks like a run request")), "unblock", "the words never move a row");
  assert.equal(needsGroup(thread("h", "failed", "needs", { attention: { state: "failed", section: "needs", reason: "boom", group: "unblock" } })), "unblock");
  assert.equal(needsGroup(coded("s", "settle", "Settle: PR #12 merged")), "settle", "V0.settle-subgroup: settle offers land in Settle");
  assert.equal(needsGroup(coded("i", "later" as NeedsCode, "x")), "unblock", "a code this front does not know is Unblock");
});

test("V0.old-routes-end: a row without a group code (a host older than V0.row-group-code) is Unblock; its words are not read", () => {
  assert.equal(needsGroup(thread("a", "asking", "needs", { decisions: [ask] })), "unblock");
  assert.equal(needsGroup(blocked("f", "Run: rebuild")), "unblock");
  assert.equal(needsGroup(blocked("e", "PR: Ready", { changes: [need("ready")] })), "unblock");
});

test("V0.your-move, V0.settle-subgroup: rows sort Answer -> Approve -> Unblock -> Settle and each group is labelled once", () => {
  const ts = [
    thread("offer", "blocked", "needs", { attention: { state: "blocked", section: "needs", reason: "Settle: done", group: "settle", word: "Settle", subject: "done" } }),
    thread("fail", "failed", "needs", { attention: { state: "failed", section: "needs", group: "unblock" } }),
    thread("merge", "asking", "needs", { attention: { state: "asking", section: "needs", group: "approve" }, decisions: [merge] }),
    thread("q1", "asking", "needs", { attention: { state: "asking", section: "needs", group: "answer" }, decisions: [ask], activityAt: "2026-11-18T10:00:00Z" }),
    thread("q2", "asking", "needs", { attention: { state: "asking", section: "needs", group: "answer" }, decisions: [ask], activityAt: "2026-11-18T09:00:00Z" }),
  ];
  const rows = sections(Object.fromEntries(ts.map((t) => [t.id, t]))).needs;
  assert.deepEqual(rows.map((t) => t.id), ["q2", "q1", "merge", "fail", "offer"]);
  assert.deepEqual(needsHeads(rows), { q2: "Answer", merge: "Approve", fail: "Unblock", offer: "Settle" });
});

test("V0.your-move: a row that left Your move and keeps its place starts no group", () => {
  const rows = [thread("open", "working", "working"), thread("q", "asking", "needs", { attention: { state: "asking", section: "needs", group: "answer" }, decisions: [ask] })];
  assert.deepEqual(needsHeads(rows), { q: "Answer" });
});
