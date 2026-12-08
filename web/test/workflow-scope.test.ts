// V0.workflow-scope: a merge card whose PR Fyr's gh login cannot merge (it edits .github/workflows/ and the login
// lacks the workflow scope) links the PR on GitHub where Merge stood, with why, on desktop and phone alike.
import { test } from "node:test";
import assert from "node:assert/strict";
import { approvalView } from "../src/approval-view.ts";
import { changeGitHubMerge, decisionGitHubMerge, GITHUB_MERGE } from "../src/workflow-scope.ts";
import type { Change, Decision } from "../src/types.ts";

const url = "https://github.com/acme/app/pull/8";
const merge = { id: "d1", kind: "effect", effect: { action: "pr.merge", args: { pr: url, change: "c1", head: "7333251aa" }, reason: "" } } as unknown as Decision;
const change = (missingScope?: string) => ({ id: "c1", pr: { url, number: 8, missingScope } }) as unknown as Change;

test("the card links GitHub with why when the login lacks the scope", () => {
  const v = approvalView(merge, { cwd: "/w", host: "host-a", changes: [change("workflow")] });
  assert.ok(v.github);
  assert.equal(v.github.url, url);
  assert.match(v.github.why, /lacks the workflow scope/);
  assert.match(v.github.why, /\.github\/workflows\//);
  assert.equal(GITHUB_MERGE, "Merge on GitHub");
  // the decline stays the owner's choice
  assert.equal(v.change, true);
});

test("a PR Fyr can merge keeps the Merge button", () => {
  assert.equal(approvalView(merge, { cwd: "/w", changes: [change()] }).github, null);
  assert.equal(decisionGitHubMerge({ changes: [change()] }, merge), null);
  assert.equal(changeGitHubMerge(change()), null);
});

test("only a merge decision links GitHub", () => {
  const deploy = { id: "d2", kind: "effect", effect: { action: "fyr.deploy", args: {}, reason: "" } } as unknown as Decision;
  assert.equal(decisionGitHubMerge({ changes: [change("workflow")] }, deploy), null);
  assert.deepEqual(decisionGitHubMerge({ changes: [change("workflow")] }, merge)?.url, url);
});
