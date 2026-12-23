import { test } from "node:test";
import assert from "node:assert/strict";
import { buildConversation, pace, type Item } from "../src/features/thread/conversation.ts";

let seq = 0;
const ev = (type: string, data: unknown) => ({ seq: ++seq, at: new Date(1_700_000_000_000 + seq * 1000).toISOString(), subject: "t", type, data });
const pr = "https://github.com/acme/app/pull/12";
const args = { change: "c_1", head: "abc123", method: "squash", pr, title: "fix: the sort menu" };
const lines = (items: Item[]) => items.map((it) => (it.kind === "milestone" ? `${it.tone}: ${it.line}` : it.kind === "note" ? `note: ${it.line}` : it.kind));

test("V0.thread-milestones: a merge is asked once, merged with its next step, and the host's merged fact is not said twice", () => {
  const merge = { decision: { id: "d_1", kind: "effect", effect: { action: "pr.merge", args }, brief: { what: "The sort opens a menu" } } };
  const items = buildConversation([
    ev("decision.closed", { id: "d_0", answer: "Not asked: a required check has not reported on abc123: review", gate: true, reason: "a required check has not reported on abc123: review", action: "pr.merge", args }),
    ev("decision.opened", merge),
    ev("decision.opened", merge), // opened again after CI ran again
    ev("effect.result", { action: "pr.merge", args, ok: true, text: "", then: "dev" }),
    ev("milestone", { change: "c_1", text: "PR #12: merged", ok: true, phase: "merged" }),
    ev("milestone", { change: "c_1", text: "Deploy to dev on PR #12: succeeded", ok: true }),
  ]);
  assert.deepEqual(lines(items), [
    "note: merge ask not shown yet: a required check has not reported on abc123: review",
    "info: Asked you to merge PR #12 · fix: the sort menu",
    "ok: Merged PR #12 · fix: the sort menu · the agent checks it on dev next",
    "ok: Deploy to dev on PR #12: succeeded",
  ]);
});

test("V0.thread-milestones: a merge Fyr approved itself says auto-merge; a failed or declined one says so", () => {
  const items = buildConversation([
    ev("decision.closed", { id: "d_2", answer: "Auto-approved: acme/app merges without a press (head abc123).", auto: true, action: "pr.merge", args }),
    ev("effect.result", { action: "pr.merge", args, ok: true, text: "", settles: true }),
    ev("effect.result", { action: "pr.merge", args, ok: false, text: "Pull request is not mergeable" }),
    ev("effect.result", { action: "pr.merge", args, ok: false, declined: true, text: "The owner said Not yet." }),
  ]);
  assert.deepEqual(lines(items), [
    "ok: Auto-approved: acme/app merges without a press (head abc123).",
    "ok: Merged PR #12 (auto-merge) · fix: the sort menu · the thread settles once it lands",
    "fail: Merging PR #12 failed: Pull request is not mergeable",
    "info: You did not merge PR #12: The owner said Not yet.",
  ]);
});

test("V0.thread-milestones: the owner's choices read as choices, skipped ones left out; a failed fact is a failure", () => {
  const items = buildConversation([
    ev("decision.closed", { id: "d_3", asked: true, answer: "Which label? → Slutpris\nKeep the photo? → (skipped)" }),
    ev("milestone", { change: "c_1", text: "CI on PR #12: failed", ok: false }),
  ]);
  assert.deepEqual(lines(items), ["ok: You chose: Slutpris", "fail: CI on PR #12: failed"]);
  const m = items[0] as Extract<Item, { kind: "milestone" }>;
  assert.equal(m.full, "Which label? → Slutpris\nKeep the photo? → (skipped)");
});

test("V0.thread-milestones: a milestone is never folded into the agent's work", () => {
  const msg = (content: unknown[]) => ev("msg", { type: "assistant", parent_tool_use_id: null, message: { content } });
  const items = buildConversation([
    ev("run.started", {}),
    msg([{ type: "tool_use", id: "b1", name: "Bash", input: { command: "ls" } }]),
    ev("milestone", { change: "c_1", text: "CI on PR #12: passed", ok: true }),
    msg([{ type: "tool_use", id: "b2", name: "Bash", input: { command: "ls" } }]),
    msg([{ type: "text", text: "Done." }]),
  ]);
  const shown = pace(items).filter((en) => en.kind === "item" && en.item.kind === "milestone");
  assert.equal(shown.length, 1);
  assert.equal(shown[0].kind === "item" && shown[0].role, "outcome");
});

test("V0.goal-rules-client: the thread says that a goal's rule settled or restarted it", () => {
  const items = buildConversation([
    ev("goal.restarted", { goal: "goal_1", title: "Fast start", message: "signal: killed" }),
    ev("goal.settled", { goal: "goal_1", title: "Fast start", why: "answered" }),
  ]);
  assert.deepEqual(lines(items), ["info: Restarted once by the rule of the goal “Fast start”", "ok: Settled by the rule of the goal “Fast start”"]);
});
