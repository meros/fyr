// V0.one-decision: one decision component everywhere; the safe default is the night primary and the only choice Enter
// takes, and only on the focused card (src/decision.ts).
import { test } from "node:test";
import assert from "node:assert/strict";
import { approvalView } from "../src/features/thread/approval-view.ts";
import { briefView, cardEnter, decisionChoices, decisionHead, decisionLead, defaultChoice, factsLine, lookAtRef, optionLook, riskLine, sameAsRunCard, shotPairs } from "../src/features/thread/decision.ts";
import type { Change } from "../src/state/types/change.ts";
import type { Decision } from "../src/state/types/thread.ts";

const approval = { id: "a1", kind: "approval", tool: "Bash", input: { command: "git status" } } as Decision;
const effect = (action: string, args: Record<string, unknown> = {}) => ({ id: "e1", kind: "effect", effect: { action, args, reason: "" } }) as Decision;
const URL = "https://example.com/acme/x/pull/4170";
const merge = effect("pr.merge", { pr: URL });
const pr = { url: URL, number: 4170, title: "Fix the search field", checks: "pass", review: "APPROVED" };

test("a merge ask: Merge is the one primary and the default; Not yet and Change… are secondary", () => {
  const cs = decisionChoices(approvalView(merge, { cwd: "/w" }, pr));
  assert.deepEqual(cs.map((c) => [c.id, c.label, c.primary, c.danger]), [["yes", "Merge", true, false], ["no", "Not yet", false, false], ["change", "Change…", false, false]]);
  assert.equal(cs.filter((c) => c.primary).length, 1);
  assert.equal(defaultChoice(cs)?.id, "yes");
  assert.deepEqual(cs.map((c) => c.key), ["1", "2", ""]);
});

test("a tool approval and an effect: the yes is the default", () => {
  assert.equal(defaultChoice(decisionChoices(approvalView(approval, { cwd: "/w" })))?.label, "Allow");
  assert.equal(defaultChoice(decisionChoices(approvalView(effect("fyr.deploy"), { cwd: "/w" })))?.label, "Update Fyr");
});

test("a sensitive merge has no default: its yes is red and Enter does nothing", () => {
  const cs = decisionChoices(approvalView(effect("pr.merge", { pr: URL, sensitive: "promotes to production" }), { cwd: "/w" }, pr));
  const yes = cs.find((c) => c.id === "yes")!;
  assert.equal(yes.danger, true);
  assert.equal(yes.primary, false);
  assert.equal(defaultChoice(cs), null);
  assert.equal(cardEnter({ key: "Enter", onCard: true }, cs), null);
});

test("a merge Fyr cannot do has no yes button (GitHub's link stands for it) and no default", () => {
  const changes = [{ id: "c1", pr: { url: URL, number: 4170, missingScope: "workflow" }, offers: [] }] as unknown as Change[];
  const v = approvalView(merge, { cwd: "/w", changes }, pr);
  assert.ok(v.github);
  const cs = decisionChoices(v);
  assert.equal(cs.some((c) => c.id === "yes"), false);
  assert.equal(defaultChoice(cs), null);
});

test("Enter takes the default only on the focused card, never repeated or while composing", () => {
  const cs = decisionChoices(approvalView(merge, { cwd: "/w" }, pr));
  assert.equal(cardEnter({ key: "Enter", onCard: true }, cs), "yes");
  assert.equal(cardEnter({ key: "Enter", onCard: false }, cs), null, "a button or field inside takes Enter itself; elsewhere it is not the card's");
  assert.equal(cardEnter({ key: "Enter", onCard: true, repeat: true }, cs), null, "a key held since before is no answer");
  assert.equal(cardEnter({ key: "Enter", onCard: true, isComposing: true }, cs), null);
  assert.equal(cardEnter({ key: " ", onCard: true }, cs), null);
});

test("the head and the title are one line: the label with CI and review; the PR's title under it", () => {
  const v = approvalView(merge, { cwd: "/w" }, pr);
  assert.equal(decisionHead(v, pr), "Merge #4170 · CI green · approved");
  assert.equal(decisionLead(v, pr), "Fix the search field");
  assert.equal(decisionHead(v, { ...pr, checks: "fail", review: "CHANGES_REQUESTED" }), "Merge #4170 · CI failing · changes requested");
  assert.equal(decisionHead(v, null), "Merge #4170");
  const bare = approvalView(merge, { cwd: "/w" });
  assert.equal(decisionLead(bare, null), "", "no title known: no second line that repeats the head");
  // other cards keep their question
  const a = approvalView(approval, { cwd: "/w" });
  assert.equal(decisionHead(a), "Approval");
  assert.equal(decisionLead(a), a.title);
});

test("the suggested option: the ask tool's recommended, or Claude's '(Recommended)' label, never the first by itself", () => {
  assert.deepEqual(optionLook({ label: "Swipe down", recommended: true }), { label: "Swipe down", suggested: true });
  assert.deepEqual(optionLook({ label: "Buffer 50 (Recommended)" }), { label: "Buffer 50", suggested: true });
  assert.deepEqual(optionLook({ label: "Tap outside" }), { label: "Tap outside", suggested: false });
});

test("a Copy-only command equal to a waiting Run card's is folded; another command is not", () => {
  const waiting = [{ command: "udisksctl mount -b /dev/sdc1\nnfc-mint --device /dev/sdc1" }];
  assert.equal(sameAsRunCard("sudo nfc-mint --device /dev/sdc1\nudisksctl mount -b /dev/sdc1", waiting), true);
  assert.equal(sameAsRunCard("udisksctl mount -b /dev/sdc1", waiting), false);
  assert.equal(sameAsRunCard("udisksctl mount -b /dev/sdc1", []), false);
  assert.equal(sameAsRunCard("", [{ command: "" }]), false);
});

// V0.merge-brief: the merge card splits what Fyr knows from what the agent says, and its depth follows the risk.
const briefed = (brief: unknown, facts?: unknown) => ({ id: "e2", kind: "effect", effect: { action: "pr.merge", args: { pr: URL }, brief, facts } }) as Decision;
const facts = { files: 4, additions: 120, deletions: 8, kinds: ["ui", "tests"] };

test("merge brief: Fyr's facts are one line of size and kinds; CI and review stay in the head line", () => {
  assert.equal(factsLine(facts), "4 files +120 −8 · UI, tests");
  assert.equal(factsLine({ files: 1, additions: 1, deletions: 0, more: false }), "1 file +1 −0");
  assert.equal(factsLine({ files: 100, additions: 9, deletions: 9, more: true }), "100+ files +9 −9");
  const v = briefView(briefed(undefined, facts));
  assert.equal(v?.known, "4 files +120 −8 · UI, tests", "CI and review are the head line's, not repeated");
  assert.equal(v?.says, null, "no brief: the agent says nothing");
  assert.equal(briefView(effect("fyr.deploy")), null, "not a merge: no brief");
});

test("merge brief: low risk with nothing to look at is one line; pictures, places or sensitive paths make it full", () => {
  const low = { what: "The search field keeps its text", risk: "low", riskWhy: "one component", verified: ["make test"] };
  assert.equal(briefView(briefed(low, facts))?.depth, "line");
  assert.equal(briefView(briefed({ ...low, risk: "medium" }, facts))?.depth, "full");
  assert.equal(briefView(briefed({ ...low, lookAt: [{ file: "a.ts" }] }, facts))?.depth, "full");
  assert.equal(briefView(briefed({ ...low, evidence: [{ attachment: "x", label: "after" }] }, facts))?.depth, "full");
  const sens = briefView(briefed(low, { ...facts, sensitive: [".github/workflows/pr.yml"] }));
  assert.equal(sens?.depth, "full", "Fyr's sensitive path outweighs the agent's low");
  assert.deepEqual(sens?.sensitive, [".github/workflows/pr.yml"]);
  assert.equal(riskLine("low", "one component"), "Low risk: one component");
  assert.equal(riskLine("", "x"), "");
});

test("merge brief: a high risk opens the named hunks; a lower one folds them", () => {
  const look = [{ file: "web/src/a.tsx", lines: "40-62", why: "the new guard", hunk: "@@ -40 +40 @@\n+x" }];
  assert.equal(briefView(briefed({ risk: "high", lookAt: look }))?.hunksOpen, true);
  assert.equal(briefView(briefed({ risk: "medium", lookAt: look }))?.hunksOpen, false);
  assert.equal(lookAtRef({ file: "web/src/a.tsx", lines: "40-62" }), "web/src/a.tsx:40-62");
  assert.equal(lookAtRef({ file: "go.mod", lines: "" }), "go.mod");
});

test("merge brief: shots pair a before with its after by pair name, in the agent's order; a link stays a link", () => {
  const { pairs, links } = shotPairs([
    { attachment: "d2", label: "after", pair: "desktop" },
    { attachment: "d1", label: "before", pair: "desktop" },
    { attachment: "p1", label: "before", pair: "phone" },
    { attachment: "p2", label: "after", pair: "phone" },
    { attachment: "x", label: "after", pair: "phone" },
    { url: "https://example.com/log", title: "log" },
  ]);
  assert.deepEqual(
    pairs.map((p) => [p.name, p.before?.attachment, p.after?.attachment, p.other.map((o) => o.attachment)]),
    [
      ["desktop", "d1", "d2", []],
      ["phone", "p1", "p2", ["x"]],
    ],
  );
  assert.deepEqual(links.map((l) => l.url), ["https://example.com/log"]);
});
