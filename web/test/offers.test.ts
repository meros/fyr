import { test } from "node:test";
import assert from "node:assert/strict";
import { actionEventLine, canEnd, canPark, declineArgs, parkArgs, parkedLine,offerLook, endArgs, endChangeAsk, runState, settleLine, changeChip, changeEventLine, headerPrs, offerDetail, phaseText, pressArgs, rail, shownOffers, unavailable } from "../src/features/thread/offers.ts";
import type { Change, Offer, OfferRun } from "../src/state/types/change.ts";

const at = "2026-11-15T09:00:00Z";
const change = (p: Partial<Change>): Change => ({ id: "c_1", key: "k", kind: "infra", title: "api replicas", phase: "working", phaseBy: "agent", createdAt: at, updatedAt: at, ...p });
const offer = (p: Partial<Offer>): Offer => ({ id: "a", label: "Apply", run: "script", argv: ["terraform", "apply", "plan.out"], by: "agent", digest: "d1", ...p });

test("the phase rail and its words; a reported phase says so (V0.59 (8))", () => {
  assert.deepEqual(rail({ phase: "landed" }).steps.map((s) => s.state), ["done", "done", "now", "ahead"]);
  assert.equal(rail({ phase: "reverted" }).end, "reverted");
  assert.equal(phaseText({ phase: "landed", phaseBy: "agent", label: "applied" }), "landed (reported) · applied");
  assert.equal(phaseText({ phase: "review", phaseBy: "observed" }), "review");
});

test("an ended change has no rail, only its end word; the header drops the chip of an ended main PR", () => {
  // V0.73 (2): "abandoned" showed twice on each card (header and a one-segment rail), and "#88 missing" stayed in the header.
  assert.deepEqual(rail({ phase: "abandoned" }).steps, []);
  const pr = { url: "https://github.com/acme/app/pull/88", repo: "acme/app", number: 88, state: "MISSING" as const, checks: "none" as const, conflict: false };
  assert.deepEqual(headerPrs({ pr, changes: [change({ key: "pr:acme/app#88", phase: "abandoned", phaseBy: "observed" })] }), []);
  assert.deepEqual(headerPrs({ pr: { ...pr, state: "OPEN" }, changes: [change({ key: "x", evidence: [{ kind: "pr", url: pr.url }], phase: "abandoned", phaseBy: "owner" })] }), []);
  assert.equal(headerPrs({ pr: { ...pr, state: "OPEN" }, changes: [change({ key: "pr:acme/app#88", phase: "review" })] })[0]?.number, 88);
  // SPEC V0.98 (6): a reverted change is done; the header never shows a done change's PR.
  assert.deepEqual(headerPrs({ pr: { ...pr, state: "MERGED" }, changes: [change({ key: "pr:acme/app#88", phase: "reverted" })] }), []);
  assert.deepEqual(headerPrs({ pr: null, changes: [] }), []);
});

test("actions: phases, a bound revision, a running one (V0.60 (3))", () => {
  const c = change({ phase: "review", revisions: [{ id: "p2", by: "agent", at }] });
  assert.equal(unavailable(offer({ revision: "p1" }), [], c), "The change has a newer revision than p1");
  assert.equal(unavailable(offer({}), [{ action: "a", label: "Apply", by: "owner", at, running: true, ok: false }], c), "It is running");
  assert.equal(unavailable(offer({ revision: "p2" }), [], c), null);
  const shown = shownOffers([offer({ id: "x", when: ["landed"] }), offer({ id: "y" }), offer({ id: "z", primary: true })], c);
  assert.deepEqual(shown.map((o) => o.id), ["z", "y"]);
  assert.deepEqual(pressArgs("c_1", offer({})), { on: "c_1", action: "a", digest: "d1" });
});

test("what a press does is shown before it (V0.60 (7))", () => {
  assert.equal(offerDetail(offer({ argv: ["bash", "-c", "make e2e && echo ok"] }), "/src/app"), "Runs bash -c 'make e2e && echo ok' in /src/app");
  assert.equal(offerDetail(offer({ run: "agent", prompt: "Fix CI", in: "new", argv: undefined })), "Starts a new thread: Fix CI");
  assert.equal(offerDetail(offer({ run: "fyr", effect: "pr.merge", argv: undefined })), "Fyr merges the PR");
});

test("the inbox chip: the most urgent change that is not a PR, only without an open PR (V0.59 (8))", () => {
  const prChange = change({ id: "c_pr", title: "PR", evidence: [{ kind: "pr", url: "u" }], conditions: [{ type: "checks", status: "fail", source: "observed", at }] });
  const failing = change({ id: "c_2", title: "Raise api replicas to four now", conditions: [{ type: "health", status: "fail", source: "agent", at }] });
  const quiet = change({ id: "c_3", title: "Doc", phase: "review" });
  const chip = changeChip({ changes: [prChange, quiet, failing], pr: null });
  assert.equal(chip?.text, "Raise api replicas to f… · health failed +1");
  assert.equal(chip?.cls, "fail");
  assert.equal(changeChip({ changes: [prChange, quiet, failing], pr: null }, true)?.text, "health failed +1");
  assert.equal(changeChip({ changes: [failing], pr: { url: "u", number: 1, state: "OPEN" } as never }), null);
  assert.equal(changeChip({ changes: [change({ phase: "abandoned" })], pr: null }), null);
});

test("conversation lines for change and action events", () => {
  assert.equal(changeEventLine({ op: "status", change: { title: "api", phase: "landed", phaseBy: "agent", label: "applied" } }), "Change “api” · landed (reported) · applied");
  assert.deepEqual(actionEventLine({ label: "Apply", title: "the change “api”" }), { line: "You pressed “Apply” on the change “api”", ok: true });
  assert.deepEqual(actionEventLine({ label: "Roll back", ended: true, ok: false, exit: 3 }), { line: "“Roll back” failed (exit 3)", ok: false });
});

// review 2026-11-15, SPEC V0.59 (7): settle_when on a change shows on the thread's "settles when" chip.
test("settleLine names the change and the phase it waits for", () => {
  assert.equal(settleLine({ changes: [] }), null);
  assert.equal(settleLine({ changes: [], settleWhenDone: true }), "settles when done");
  assert.equal(settleLine({ changes: [], settleWhenMerged: true }), "settles when merged");
  const changes = [change({ id: "c_1", key: "replicas", title: "api replicas" })];
  assert.equal(settleLine({ changes, settleWhen: { change: "c_1", phase: "live" } }), "settles when api replicas is live");
  assert.equal(settleLine({ changes, settleWhen: { change: "replicas", phase: "landed" } }), "settles when api replicas is landed", "by key too");
  assert.equal(settleLine({ changes, settleWhen: { change: "c_9", phase: "live" } }), "settles when c_9 is live", "an unknown change by its id");
});

test("V0.72: End this change on every change that has not ended, with Fyr's confirmation", () => {
  const pr = change({ kind: "code", title: "acme/app#88", phase: "review", phaseBy: "observed", evidence: [{ kind: "pr", url: "https://github.com/acme/app/pull/88" }] });
  assert.equal(canEnd(pr), true);
  assert.equal(canEnd(change({ phase: "abandoned" })), false);
  assert.equal(canEnd(change({ phase: "landed" })), true);
  assert.equal(canEnd(change({ threads: ["t1"] })), true, "V0.101: Abandon on a host record too; the host routes it");
  const a = endChangeAsk(pr);
  assert.equal(a.title, "End “acme/app#88”?", "V0.dialogs-review round 2 (10): the title names the change it ends");
  assert.equal(endChangeAsk(change({ title: "" })).title, "End this change?", "a change without a title");
  assert.equal(a.confirm, "End change");
  assert.equal(a.danger, true, "V0.dialogs-review (28): ending cannot be taken back, so the button is red");
  assert.equal(a.text, "Fyr stops watching its PR and removes its actions. The agent is told; more work on it becomes a new change.");
  assert.deepEqual(a.choice?.options.map((o) => o.value), ["abandoned", "reverted"]);
  assert.equal(a.choice?.value, "abandoned", "abandoned is the default");
  assert.equal(endChangeAsk(change({})).text, "Fyr stops watching it and removes its actions. The agent is told; more work on it becomes a new change.");
  assert.deepEqual(endArgs(pr, a), { change: "c_1", phase: "abandoned" });
  a.choice!.value = "reverted";
  a.reason!.value = "  a test fixture ";
  assert.deepEqual(endArgs(pr, a), { change: "c_1", phase: "reverted", reason: "a test fixture" });
  assert.equal(phaseText({ phase: "abandoned", phaseBy: "observed", label: "the PR does not exist on GitHub" }), "abandoned · the PR does not exist on GitHub");
});

// SPEC 0.5 V0.75 (1): a used action turns quiet in place, with its result on the button (#62).
test("an action's state comes from its newest run", () => {
  const r = (p: Partial<OfferRun>): OfferRun => ({ action: "a", label: "Apply", by: "owner", at, ok: true, ...p });
  assert.equal(runState([], "a"), "fresh");
  assert.equal(runState([r({ action: "other", running: true })], "a"), "fresh", "another action's run does not count");
  assert.equal(runState([r({ running: true })], "a"), "running");
  assert.equal(runState([r({})], "a"), "ok");
  assert.equal(runState([r({ action: "other" }), r({})], "a"), "ok");
  assert.equal(runState([r({}), r({ ok: false, exit: 1 })], "a"), "failed", "the newest run of this action wins");
});

// SPEC 0.5 V0.75 (1), #62: one helper gives the button its state, class, mark and result; the label of a used action
// carries the time of its last run.
test("a button shows its action's newest run on itself", () => {
  const r = (p: Partial<OfferRun>): OfferRun => ({ action: "a", label: "Apply", by: "owner", at, ok: true, ...p });
  const o = { id: "a", label: "Apply", run: "script", primary: true } as Offer;
  const clock = (iso: string) => iso.slice(11, 16);
  const look = (runs: OfferRun[]) => { const l = offerLook(o, runs, clock); return [l.state, l.cls, l.mark, l.word]; };
  assert.deepEqual(look([]), ["fresh", " p", "", ""], "an unused primary action keeps its weight");
  assert.deepEqual(look([r({ running: true })]), ["running", "", "", " · running…"]);
  assert.deepEqual(look([r({ endedAt: "2026-11-15T20:57:00Z" })]), ["ok", " used", "✓ ", " · 20:57"], "a used action is quiet and says when it ran");
  assert.deepEqual(look([r({ ok: false, exit: 1 })]), ["failed", " bad", "✕ ", " · failed (exit 1)"], "a failure is loud");
});

test("SPEC V0.101: Not now on a Ready or failure cause of the host; an ask is declined; parked says when it comes back", () => {
  const failure = { cause: "failure" as const, text: "apply failed", head: "abc1234" };
  assert.equal(canPark(change({ need: failure })), true);
  assert.equal(canPark(change({ need: { cause: "ready", text: "Merge", head: "a1b2c3d4" } })), true);
  assert.equal(canPark(change({ conditions: [{ type: "apply", status: "fail", source: "agent", at }] })), false, "the client never derives a cause");
  assert.equal(canPark(change({ need: { cause: "ask", ask: "d1" } })), false, "an ask is declined, not parked");
  assert.equal(canPark(change({ need: { cause: "fixing", muted: true } })), false, "the agent is on it");
  assert.equal(canPark(change({ need: failure, threads: ["t1"] })), false, "a host record is not the thread's");
  assert.deepEqual(parkArgs(change({ need: failure })), { change: "c_1" });
  assert.deepEqual(declineArgs({ ask: "d1" }), { decisionId: "d1", allow: false });
  assert.equal(parkedLine(change({}), () => "09:00"), null);
  assert.equal(parkedLine(change({ parked: { at, seen: "f" } }), () => "10:00"), "Not now · 10:00 · back when the head changes");
  const chip = changeChip({ changes: [change({ parked: { at, seen: "f" } })] });
  assert.ok(chip && !chip.text.includes("your move") && !chip.text.includes("needs you"), "the inbox chip does not say it needs you");
});
