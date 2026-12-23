// V0.workflow-scope: a merge card whose PR Fyr's gh login cannot merge (it edits .github/workflows/ and the login
// lacks the workflow scope) links the PR on GitHub where Merge stood, with why, on desktop and phone alike.
// V0.github-merge-recheck: clicking Merge on GitHub arms a bounded, debounced change.refresh on return to Fyr, and
// Check now fires change.refresh immediately without declining or marking merged on trust.
import { test } from "node:test";
import assert from "node:assert/strict";
import { approvalView } from "../src/features/thread/approval-view.ts";
import {
  GITHUB_CHECK,
  GITHUB_CHECK_DESC,
  GITHUB_CHECKING,
  GITHUB_MERGE,
  RETURN_COOLDOWN_MS,
  RETURN_MAX_CHECKS,
  RETURN_MIN_MS,
  RETURN_WINDOW_MS,
  armReturnRefresh,
  changeGitHubMerge,
  decisionGitHubMerge,
  initReturnRefresh,
  noteManualCheck,
  noteReturnLeave,
  onReturnToFyr,
} from "../src/features/changes/workflow-scope.ts";
import type { Change } from "../src/state/types/change.ts";
import type { Decision } from "../src/state/types/thread.ts";

const url = "https://github.com/acme/app/pull/8";
const merge = { id: "d1", kind: "effect", effect: { action: "pr.merge", args: { pr: url, change: "c1", head: "7333251aa" }, reason: "" } } as unknown as Decision;
const change = (missingScope?: string, checkedAt?: string) => ({ id: "c1", pr: { url, number: 8, missingScope, checkedAt } }) as unknown as Change;

test("the card links GitHub with why when the login lacks the scope", () => {
  const v = approvalView(merge, { cwd: "/w", host: "host-a", changes: [change("workflow", "2026-12-09T12:00:00Z")] });
  assert.ok(v.github);
  assert.equal(v.github.url, url);
  assert.equal(v.github.change, "c1");
  assert.equal(v.github.checkedAt, "2026-12-09T12:00:00Z");
  assert.match(v.github.why, /lacks the workflow scope/);
  assert.match(v.github.why, /\.github\/workflows\//);
  assert.equal(GITHUB_MERGE, "Merge on GitHub");
  assert.equal(GITHUB_CHECK, "Check now");
  assert.equal(GITHUB_CHECKING, "Checking…");
  assert.match(GITHUB_CHECK_DESC, /GitHub/);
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
  assert.equal(changeGitHubMerge(change("workflow"))?.change, "c1");
});

test("V0.github-merge-recheck: return refresh does not fire before Merge on GitHub is clicked", () => {
  let s = initReturnRefresh();
  s = noteReturnLeave(s);
  const r = onReturnToFyr(s, 5_000);
  assert.equal(r.refresh, false);
});

test("V0.github-merge-recheck: clicking Merge on GitHub refreshes once on return and debounces focus + visibilitychange", () => {
  let s = armReturnRefresh(initReturnRefresh(), 1_000);
  // Stray focus during the click gesture without leaving does not fire.
  let r = onReturnToFyr(s, 1_000 + RETURN_MIN_MS - 1);
  assert.equal(r.refresh, false);
  // Leaving and returning fires once.
  s = noteReturnLeave(r.state);
  r = onReturnToFyr(s, 4_000);
  assert.equal(r.refresh, true);
  // Paired focus right after visibilitychange is debounced.
  r = onReturnToFyr(r.state, 4_020);
  assert.equal(r.refresh, false);
  // A stray focus later without leaving Fyr again does not fire, even past the cooldown.
  r = onReturnToFyr(r.state, 4_000 + RETURN_COOLDOWN_MS + 1_000);
  assert.equal(r.refresh, false);
  // Even within cooldown after another leave, still debounced.
  r = onReturnToFyr(noteReturnLeave(r.state), 4_000 + RETURN_COOLDOWN_MS - 1);
  assert.equal(r.refresh, false);
  // After cooldown, a second leave and return refreshes again.
  r = onReturnToFyr(noteReturnLeave(r.state), 4_000 + RETURN_COOLDOWN_MS);
  assert.equal(r.refresh, true);
});

test("V0.github-merge-recheck: return refresh works without a blur event once past the gesture guard", () => {
  const s = armReturnRefresh(initReturnRefresh(), 1_000);
  const r = onReturnToFyr(s, 1_000 + RETURN_MIN_MS);
  assert.equal(r.refresh, true);
});

test("V0.github-merge-recheck: return refresh is bounded in count and time, and re-arms on another click", () => {
  let s = armReturnRefresh(initReturnRefresh(), 1_000);
  let now = 1_000;
  for (let i = 0; i < RETURN_MAX_CHECKS; i++) {
    now += RETURN_COOLDOWN_MS + 100;
    const r = onReturnToFyr(noteReturnLeave(s), now);
    assert.equal(r.refresh, true, `check ${i + 1} should fire`);
    s = r.state;
  }
  // Bound reached: further returns do not fire.
  const extra = onReturnToFyr(noteReturnLeave(s), now + RETURN_COOLDOWN_MS + 100);
  assert.equal(extra.refresh, false);
  // Re-clicking Merge on GitHub re-arms, and expires past RETURN_WINDOW_MS.
  const rearmed = armReturnRefresh(extra.state, now + 10_000);
  const expired = onReturnToFyr(noteReturnLeave(rearmed), now + 10_000 + RETURN_WINDOW_MS + 1);
  assert.equal(expired.refresh, false);
  assert.equal(expired.state.armedAt, null);
});

test("V0.github-merge-recheck: manual Check now debounces a trailing return event", () => {
  let s = armReturnRefresh(initReturnRefresh(), 1_000);
  s = noteReturnLeave(s);
  s = noteManualCheck(s, 5_000);
  const r = onReturnToFyr(s, 5_100);
  assert.equal(r.refresh, false);
});
