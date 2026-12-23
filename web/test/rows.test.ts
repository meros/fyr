import { test } from "node:test";
import assert from "node:assert/strict";
import { blockedReason, questionFirst, rowDetail, rowMeta, rowProjectName, rowState, stateNamesPr, trimEcho } from "../src/features/inbox/rows.ts";
import type { Decision } from "../src/state/types/thread.ts";
import { thread } from "./helpers.ts";

const asking = (d: Partial<Decision>) => thread("a", "asking", "needs", { decisions: [{ id: "d1", kind: "ask", ...d } as Decision] });

// review 2026-11-15: the desktop and the phone inbox draw a row that needs you with the same words.
test("an ask row counts its questions and shows the first", () => {
  const t = asking({ kind: "ask", questions: [{ question: "Which?", multiSelect: false, options: [] }, { question: "Why?", multiSelect: false, options: [] }] });
  assert.equal(rowState(t), "2 questions");
  assert.equal(rowMeta(t), "Which?");
});

test("an approval row uses readable action words and its subject", () => {
  const bash = asking({ kind: "approval", tool: "Bash", input: { command: "ls" } });
  assert.equal(rowState(bash), "Run command");
  assert.equal(rowMeta(bash), "Run command · ls");
  assert.equal(trimEcho(rowState(bash), rowMeta(bash)), "ls");

  const offer = asking({ kind: "approval", tool: "mcp__fyr__offer_action", input: { label: "Write ADR and spec", on: "thread", prompt: "..." } });
  assert.equal(rowState(offer), "Offer action");
  assert.equal(rowMeta(offer), "Offer action · Write ADR and spec");
  assert.equal(trimEcho(rowState(offer), rowMeta(offer)), "Write ADR and spec");

  const mcp = asking({ kind: "approval", tool: "mcp__github__get_pr", input: { title: "Fix typo" } });
  assert.equal(rowState(mcp), "Allow GitHub get pr");
  assert.equal(rowMeta(mcp), "Allow GitHub get pr · Fix typo");

  assert.equal(rowState(asking({ kind: "approval" })), "Allow tool");
  assert.equal(rowMeta(asking({ kind: "approval" })), "Allow tool");
});

test("an effect row shows its title and why", () => {
  const t = asking({ kind: "effect", effect: { action: "pr.merge", args: { pr: "https://github.com/o/r/pull/12" }, reason: "checks are green" } } as Partial<Decision>);
  assert.equal(rowMeta(t), "Merge pull request #12 · checks are green");
});

test("a failed row names the retry key only with a keyboard", () => {
  const t = thread("f", "failed", "needs", { failure: { message: "exit 1" } as never });
  assert.equal(rowState(t), "Failed");
  assert.equal(rowMeta(t, { keys: true }), "The run failed · r to retry");
  assert.equal(rowMeta(t), "The run failed");
});

test("other rows take the attention reason and the summary", () => {
  const t = thread("b", "blocked", "needs", { summary: "waiting on CI" });
  t.attention.reason = "checks failed";
  assert.equal(rowState(t), "checks failed");
  assert.equal(rowMeta(t), "waiting on CI");
});

// V0.135: the row's project is its icon; the name shows on the second line only when the icon is not an image and
// no project filter is on.
test("a row names its project only without an image icon and without a project filter", () => {
  assert.equal(rowProjectName({ name: "Fyr", image: "fy1" }, "Fyr", null), null);
  assert.equal(rowProjectName({ name: "dotfiles" }, "dotfiles", null), "dotfiles");
  assert.equal(rowProjectName({ name: "dotfiles" }, "dotfiles", "p_dot"), null);
  assert.equal(rowProjectName(undefined, "loose", null), "loose");
  assert.equal(rowProjectName(undefined, "", null), null);
});

// V0.row-calm: the line under the title does not say twice what its state word says.
test("the detail leaves out what the state word already says", () => {
  assert.equal(trimEcho("Merge #4170", "Merge pull request #4170 · CI is green"), "CI is green");
  assert.equal(trimEcho("Merge #4170", "Merge pull request #4170"), "");
  assert.equal(trimEcho("Update Fyr", "Update Fyr to a new version · Hardening"), "Hardening");
  assert.equal(trimEcho("API error", "API error 529: overloaded"), "529: overloaded");
  assert.equal(trimEcho("Merge #41", "Merge pull request #4170"), "Merge pull request #4170");
  assert.equal(trimEcho("2 questions", "Which?"), "Which?");
});

test("a row's PR chip is left out when the state word names that PR", () => {
  const t = asking({ kind: "effect", effect: { action: "pr.merge", args: { pr: "https://github.com/o/r/pull/12" } } } as Partial<Decision>);
  assert.equal(rowState(t), "Merge #12");
  assert.equal(stateNamesPr({ ...t, pr: { number: 12 } as never }), true);
  assert.equal(stateNamesPr({ ...t, pr: { number: 123 } as never }), false);
  assert.equal(stateNamesPr({ ...asking({ kind: "ask" }), pr: { number: 12 } as never }), false);
});

test("V0.row-group-code: a Needs you row puts the host's word first and its subject on the line", () => {
  const blocked = (reason: string, word?: string, subject?: string) =>
    thread("b", "blocked", "needs", { attention: { state: "blocked", section: "needs", reason, group: "approve", word, subject } });
  const t = blocked("Placement rows load in one read: Merge", "Merge", "Placement rows load in one read");
  assert.equal(rowState(t), "Merge");
  assert.ok(rowMeta(t).startsWith("Placement rows load in one read"));
  assert.deepEqual(blockedReason(blocked("Run: install the hook", "Run", "install the hook")), { word: "Run", what: "install the hook" });
  assert.deepEqual(blockedReason(blocked("Run: ", "Run")), { word: "Run", what: "" });
  // With a code and no word the reason is one line; its words are never split.
  assert.equal(rowState(blocked("Run: install the hook")), "Run: install the hook");
});

test("V0.old-routes-end: a Needs you reason without the host's word (a host before V0.row-group-code) is shown as it is", () => {
  const run = thread("r", "blocked", "needs", { attention: { state: "blocked", section: "needs", reason: "Run: install the hook" } });
  assert.equal(rowState(run), "Run: install the hook");
});

test("a long project name is cut in the text, short ones stay whole", () => {
  assert.equal(rowProjectName({ name: "acme-platform-infrastructure" }, "", null), "acme-platform…");
  assert.equal(rowProjectName({ name: "dotfiles" }, "", null), "dotfiles");
  assert.equal(rowProjectName({ name: "exactly-14-ch!" }, "", null), "exactly-14-ch!");
});

// V0.owner-words: internal/notify/text_test.go has the same cases, so the row and the push say the same.
test("a merge row says what the merge changes, after a risk to stop at", () => {
  const merge = (effect: object) => asking({ kind: "effect", effect: { action: "pr.merge", args: { pr: "https://github.com/acme/web/pull/12" }, ...effect } } as Partial<Decision>);
  assert.equal(rowState(merge({})), "Merge #12");
  assert.equal(rowDetail(merge({ reason: "CI is green" })), "CI is green");
  assert.equal(rowDetail(merge({ reason: "CI is green", brief: { what: "Orders load in one read", risk: "low" } })), "Orders load in one read");
  assert.equal(rowDetail(merge({ brief: { what: "Moves every order", risk: "high" } })), "High risk: Moves every order");
  assert.equal(rowDetail(merge({ args: { pr: "https://github.com/acme/web/pull/12", sensitive: "deploys to production" }, brief: { what: "Moves every order", risk: "high" } })), "Sensitive: Moves every order");
  assert.equal(rowDetail(merge({ reason: "Follows #12 and #11" })), "Follows #12 and #11", "a reason that names the PR stays whole");
});

test("a long question shows the sentence that asks first; a short one as written", () => {
  const bg = "The orders table has two indexes on the same column and the migration takes about ten minutes on the large shop. ";
  assert.equal(questionFirst(`${bg}Drop the old one now?`), `Drop the old one now? ${bg.trim()}`);
  assert.equal(questionFirst(`${bg}Drop the old one now? It can be made again.`), `Drop the old one now? ${bg.trim()} It can be made again.`);
  assert.equal(questionFirst("Two indexes. Drop one?"), "Two indexes. Drop one?");
  assert.equal(questionFirst(`Drop the old one now? ${bg}`), `Drop the old one now? ${bg.trim()}`);
  assert.equal(questionFirst(`${bg}Tell me which one to keep.`), `${bg}Tell me which one to keep.`);
});
