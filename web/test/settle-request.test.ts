import { test } from "node:test";
import assert from "node:assert/strict";
import { agentSettleLine, agentSettleOf, patchFor } from "../src/features/projects/projects.ts";
import { settleChip } from "../src/features/thread/runcard.ts";
import { needsGroup, rowDetail, rowState } from "../src/features/inbox/rows.ts";
import { thread } from "./helpers.ts";

test("V0.settle-request: the Settle chip shows the agent's why once the run ended, until the thread settles", () => {
  const ask = { at: "2026-11-19T10:00:00Z", why: "PR #12 merged" };
  assert.deepEqual(settleChip({ settleAsk: ask, running: false }), { label: "Settle: PR #12 merged", why: "PR #12 merged" });
  assert.equal(settleChip({ settleAsk: ask, running: true }), null);
  assert.equal(settleChip({ settleAsk: ask, running: false, settledAt: "2026-11-19T10:01:00Z" }), null);
  assert.equal(settleChip({ settleAsk: null, running: false }), null);
  assert.equal(settleChip({ settleAsk: { at: ask.at }, running: false })?.label, "Settle: the agent is done");
});

test("V0.delivered: an auto delivery shows no chip, since Fyr settles it itself; the project line names every kind", () => {
  const at = "2026-12-21T10:00:00Z";
  assert.equal(settleChip({ settleAsk: { at, why: "question answered", delivery: { kind: "answered" }, auto: true }, running: false }), null);
  assert.equal(settleChip({ settleAsk: { at, why: "ran: install", delivery: { kind: "ran", ref: "run-1", proof: "exit 0" } }, running: false })?.label, "Settle: ran: install");
  for (const w of ["merged", "pushed", "a command run", "a file written", "answer"]) assert.ok(agentSettleLine("auto").includes(w), w);
  assert.ok(!agentSettleLine("auto").includes("PR is merged"));
});

test("V0.settle-chip-rationale: a why that only repeats the thread's title gives the plain line", () => {
  const at = "2026-11-19T10:00:00Z";
  const chip = (why: string, title: string) => settleChip({ settleAsk: { at, why }, running: false, title })?.label;
  assert.equal(chip("Fix the scrollbar jump.", "Fix the scrollbar jump"), "Settle: the agent is done");
  assert.equal(chip("scrollbar jump", "Fix the scrollbar jump"), "Settle: the agent is done");
  assert.equal(chip("PR #12 merged", "Fix the scrollbar jump"), "Settle: PR #12 merged");
  assert.equal(chip("PR #12 merged", ""), "Settle: PR #12 merged");
});

test("V0.settle-request: a project asks unless set to auto, and saves ask as null", () => {
  assert.equal(agentSettleOf({}), "ask");
  assert.equal(agentSettleOf({ agentSettle: "auto" }), "auto");
  assert.deepEqual(patchFor("agentSettle", "auto"), { agentSettle: "auto" });
  assert.deepEqual(patchFor("agentSettle", "ask"), { agentSettle: null });
  assert.notEqual(agentSettleLine("ask"), agentSettleLine("auto"));
});

test("V0.settle-offer-your-move, V0.settle-subgroup: a settle offer is in Your move under Settle, and its row reads Settle", () => {
  const t = thread("s", "blocked", "needs", {
    attention: { state: "blocked", section: "needs", reason: "Settle: PR #12 merged", group: "settle", word: "Settle", subject: "PR #12 merged" },
    settleAsk: { at: "2026-11-19T10:00:00Z", why: "PR #12 merged" },
  });
  assert.equal(needsGroup(t), "settle");
  assert.equal(rowState(t), "Settle");
  assert.equal(rowDetail(t).startsWith("PR #12 merged"), true);
});
