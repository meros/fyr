import { test } from "node:test";
import assert from "node:assert/strict";
import { formatApproval, MAX_CMD_LINES, ruleOffer, RULE_SUGGEST_AFTER } from "../src/features/thread/approval.ts";
import { buildConversation, pace } from "../src/features/thread/conversation.ts";

test("formatApproval omits duplicate CommandLine and lifts BypassSandbox", () => {
  const f = formatApproval({
    input: {
      command: "gh pr create --title test",
      CommandLine: "gh pr create --title test",
      BypassSandbox: true,
      WaitMsBeforeAsync: 10000,
    },
    judgeNote: "Touches external GitHub API",
  });
  assert.equal(f.cmd, "gh pr create --title test");
  assert.equal(f.outsideSandbox, true);
  assert.equal(f.truncated, false);
  assert.equal(f.judgeNote, "Touches external GitHub API");
  assert.deepEqual(f.rest, { WaitMsBeforeAsync: 10000 });
});

test("formatApproval clamps long commands and supports omitCwd", () => {
  const lines = Array.from({ length: MAX_CMD_LINES + 5 }, (_, i) => `line ${i + 1}`);
  const full = lines.join("\n");
  const f = formatApproval({ input: { command: full, cwd: "/src/acme", BypassSandbox: false } }, { omitCwd: true });
  assert.equal(f.truncated, true);
  assert.equal(f.hiddenLines, 5);
  assert.equal(f.cmd, lines.slice(0, MAX_CMD_LINES).join("\n"));
  assert.equal(f.fullCmd, full);
  assert.equal(f.outsideSandbox, false);
  assert.deepEqual(f.rest, {});
});

test("decision.autoApproved builds a quiet note that folds with process work", () => {
  const events = [
    { seq: 1, at: "2026-11-21T10:00:00Z", subject: "t_1", type: "user", data: { text: "Run tests" } },
    { seq: 2, at: "2026-11-21T10:00:01Z", subject: "t_1", type: "run.started", data: {} },
    {
      seq: 3,
      at: "2026-11-21T10:00:02Z",
      subject: "t_1",
      type: "decision.autoApproved",
      data: { tool: "Bash", summary: "go test ./...", reason: "Routine test run", model: "gemini-4-hydrogen" },
    },
    {
      seq: 4,
      at: "2026-11-21T10:00:03Z",
      subject: "t_1",
      type: "msg",
      data: {
        type: "assistant",
        message: { content: [{ type: "tool_use", id: "t1", name: "Bash", input: { command: "go test ./..." } }] },
      },
    },
    {
      seq: 5,
      at: "2026-11-21T10:00:04Z",
      subject: "t_1",
      type: "msg",
      data: { type: "assistant", message: { content: [{ type: "text", text: "Tests passed." }] } },
    },
    { seq: 6, at: "2026-11-21T10:00:05Z", subject: "t_1", type: "run.ended", data: {} },
  ];
  const items = buildConversation(events);
  const note = items.find((i) => i.kind === "note");
  assert.ok(note && note.kind === "note");
  assert.equal(note.line, "Auto-approved Bash (go test ./...) — Routine test run");
  assert.ok(note.text.includes("[gemini-4-hydrogen]"));

  // Under default calm pacing, the note folds together with the tool call.
  const entries = pace(items);
  assert.ok(entries.some((e) => e.kind === "fold" && e.items.some((i) => i.kind === "note")));
});

// SPEC 0.5 V0.approval-rule-suggest (3): the offer mirrors core.Project.SuggestsRule.
test("ruleOffer offers the line after five allows in a row, until added, dismissed or already in the rules", () => {
  const rule = "Allow `gh-local-mark review` with any further arguments when it runs alone, optionally after one `cd` into the thread's folder or one of its worktrees (nothing else chained, piped or redirected), only inside the sandbox.";
  const d = { kind: "approval" as const, shape: { key: "gh-local-mark review", rule } };
  const p = (allows: number, closed?: "added" | "dismissed", approvalRules?: string) => ({ ruleTally: { "gh-local-mark review": { allows, closed } }, approvalRules });
  assert.equal(ruleOffer(d, p(RULE_SUGGEST_AFTER - 1)), null);
  assert.deepEqual(ruleOffer(d, p(RULE_SUGGEST_AFTER)), { key: "gh-local-mark review", words: "gh-local-mark review", outside: false, rule, allows: RULE_SUGGEST_AFTER });
  assert.equal(ruleOffer(d, p(9, "dismissed")), null);
  assert.equal(ruleOffer(d, p(9, "added")), null);
  assert.equal(ruleOffer(d, p(9, undefined, `x\n${rule}`)), null);
  assert.equal(ruleOffer({ kind: "approval" }, p(9)), null);
  assert.equal(ruleOffer(d, undefined), null);
  const out = ruleOffer({ kind: "approval", shape: { key: "gh-local-mark review +outside", rule: "r" } }, { ruleTally: { "gh-local-mark review +outside": { allows: 5 } } });
  assert.equal(out?.words, "gh-local-mark review");
  assert.equal(out?.outside, true);
});
