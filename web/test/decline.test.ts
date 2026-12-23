// V0.decline-reason: a merge ask's decline says why, the same on both fronts.
import { test } from "node:test";
import assert from "node:assert/strict";
import { approvalView } from "../src/features/thread/approval-view.ts";
import { declineArgs } from "../src/features/thread/offers.ts";
import { allowArgs } from "../src/features/thread/question.ts";
import { allowCommit } from "../src/app/mobile.ts";
import type { Decision } from "../src/state/types/thread.ts";

const merge = { id: "d1", kind: "effect", effect: { action: "pr.merge", args: { pr: "https://example.com/acme/x/pull/15" }, reason: "" } } as Decision;
const deploy = { id: "d2", kind: "effect", effect: { action: "fyr.deploy", args: {}, reason: "" } } as Decision;

test("a merge card offers Not yet and Change…; another effect keeps Not now", () => {
  const v = approvalView(merge, {});
  assert.equal(v.no, "Not yet");
  assert.equal(v.change, true);
  assert.match(v.noDesc, /does not ask why/);
  const o = approvalView(deploy, {});
  assert.equal(o.no, "Not now");
  assert.equal(o.change, false);
});

test("the card's no sends Not yet, or Change with the owner's line", () => {
  assert.deepEqual(allowArgs(merge, false), { decisionId: "d1", allow: false, reason: "notyet" });
  assert.deepEqual(allowArgs(merge, false, "  split the migration out "), { decisionId: "d1", allow: false, reason: "change", text: "split the migration out" });
  assert.deepEqual(allowArgs(merge, true), { decisionId: "d1", allow: true });
  assert.deepEqual(allowArgs(deploy, false), { decisionId: "d2", allow: false });
});

test("the change card's need line sends the same", () => {
  assert.deepEqual(declineArgs({ ask: "d1", action: "pr.merge" }), { decisionId: "d1", allow: false, reason: "notyet" });
  assert.deepEqual(declineArgs({ ask: "d1", action: "pr.merge" }, "rename it"), { decisionId: "d1", allow: false, reason: "change", text: "rename it" });
});

test("the phone's Change… sends only with a line", () => {
  assert.deepEqual(allowCommit(merge, "change", " "), { label: "Say what to change", enabled: false, act: "none" });
  assert.deepEqual(allowCommit(merge, "change", "rename it"), { label: "Send", enabled: true, act: "submit" });
  assert.equal(allowCommit(merge, "deny").label, "Not yet");
});
