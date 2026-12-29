// V0.runs-on-sheet, decision 0055: one sheet for what runs a thread. The list of choices, what a pick changes, what it
// sends, the line about the conversation, and why another provider has to wait.
import { test } from "node:test";
import assert from "node:assert/strict";
import { awayPick, choosePick, contextLine, modelArgs, moveWaits, ownPick, runsOnButton, runsOnChange, runsOnChoices } from "../src/features/thread/runs-on.ts";
import { modelChoices } from "../src/features/providers/model-choice.ts";
import { hid, thread } from "./helpers.ts";
import type { Profile, Project } from "../src/state/types/project.ts";

const E = ["low", "medium", "high", "max"];
const claude: Profile = {
  id: "claude", name: "Claude", color: "", models: ["claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"], defaultModel: "claude-opus-5-5", defaultEffort: "high",
  modelCaps: [{ id: "claude-opus-5-5", efforts: E }, { id: "claude-sonnet-5-5", efforts: ["low", "medium", "high"] }, { id: "claude-haiku-5-5" }],
};
const acme: Profile = { id: "acme", name: "Claude (acme)", color: "", models: ["claude-sonnet-5-5"], modelCaps: [{ id: "claude-sonnet-5-5", efforts: ["low", "medium", "high"] }] };
const dead: Profile = { id: "dead", name: "Work", color: "", models: ["x"], unavailable: "Needs a login." };
const all = [acme, claude, dead];
const A = hid("HOST-A");
const B = hid("HOST-B");
const th = (o = {}) => thread("HOST-A/t1", "seen", "seen", { hostId: A, profile: "claude", model: "claude-opus-5-5", effort: "max", ...o });

test("the one list: the thread's own provider first, then the others; on another host, that host's", () => {
  assert.deepEqual(runsOnChoices(th(), A, all).map((p) => p.id), ["claude", "acme", "dead"]);
  assert.deepEqual(runsOnChoices(th(), B, all).map((p) => p.id), ["acme", "claude", "dead"]);
});

test("a strict project offers only what it allows, beside the provider the thread already runs on", () => {
  const only = (ids: string[]) => ({ id: "p1", name: "Web", color: "blue", ownProviders: true, providers: { strict: true, primary: ids.map((profile) => ({ profile })), fallback: [] } }) as unknown as Project;
  assert.deepEqual(runsOnChoices(th(), A, all, only([])).map((p) => p.id), ["claude"]);
  assert.deepEqual(runsOnChoices(th(), A, all, only(["acme"])).map((p) => p.id), ["claude", "acme"]);
  assert.deepEqual(runsOnChoices(th(), B, all, only([])).map((p) => p.id), [], "nothing on another host when the policy is empty");
});

test("what a pick changes, and only that is sent", () => {
  const t = th();
  const own = ownPick(t, claude);
  assert.deepEqual(own, { profile: "claude", model: "claude-opus-5-5", effort: "max" });
  assert.equal(runsOnChange(t, own, own, A), "none");
  const sonnet = choosePick(t, claude, claude, own, "claude-sonnet-5-5", true);
  assert.deepEqual(sonnet, { profile: "claude", model: "claude-sonnet-5-5", effort: "high" }, "the nearest effort");
  assert.equal(runsOnChange(t, own, sonnet, A), "model");
  assert.deepEqual(modelArgs(own, sonnet, claude), { model: "claude-sonnet-5-5", effort: "high" });
  assert.deepEqual(modelArgs(own, { ...own, effort: "low" }, claude), { effort: "low" });
  // a model without effort leaves the thread's effort for the next one that takes it
  assert.deepEqual(modelArgs(own, choosePick(t, claude, claude, own, "claude-haiku-5-5", true), claude), { model: "claude-haiku-5-5" });
  const away = choosePick(t, claude, acme, own, "claude-sonnet-5-5", true);
  assert.equal(runsOnChange(t, own, away, A), "provider");
  assert.deepEqual(away, awayPick(t, claude, acme));
  assert.equal(runsOnChange(t, own, own, B), "host");
  // back to the thread's own choice is no change
  assert.deepEqual(choosePick(t, claude, claude, away, "claude-opus-5-5", true), own);
});

test("the thread's own provider that cannot run, or a model that is off, still stands in the list as the picked one", () => {
  const c = modelChoices([dead], { profile: "dead", model: "x" });
  assert.equal(c[0].model, "x");
  assert.equal(c[0].why, "Needs a login.");
  const off = th({ model: "claude-opus-5-1" });
  assert.deepEqual(choosePick(off, claude, claude, ownPick(off, claude), "claude-opus-5-1", true), ownPick(off, claude));
  assert.equal(modelChoices([claude], { profile: "claude", model: "" }).at(-1)?.label, "Claude · its default model");
});

test("the line about the conversation says the consequence, never the rung", () => {
  assert.equal(contextLine("none", undefined, false), "Nothing is changed yet.");
  assert.equal(contextLine("model", undefined, false), "Keeps the conversation. The next message uses it.");
  assert.equal(contextLine("model", undefined, true), "Keeps the conversation. Used from the next message, at the latest.");
  assert.equal(contextLine("provider", "resume", false), "Keeps the conversation.");
  assert.equal(contextLine("host", "adopt", false), "The new agent starts by reading the conversation so far.");
  assert.equal(contextLine("provider", undefined, false), "", "the host has not answered yet");
});

test("why another provider has to wait, in words, from the host's own reason", () => {
  const w = (r: string, o = {}) => moveWaits(th({ unavailable: { "thread.handover": r }, ...o }), all, false);
  assert.equal(moveWaits(th(), all, true), null);
  assert.equal(w("Wait for the run to end"), "To change provider, wait for the run to end. The model and effort can change now.");
  assert.equal(moveWaits(th({ unavailable: { "thread.handover": "Answer the open question first" } }), all, true), "To change provider or host, answer the open question first. The model and effort can change now.");
  assert.equal(w("A handover is already going", { handover: { to: "acme", at: "" } }), "This thread is moving to Claude (acme) now.");
  assert.equal(w("Archived"), "Archived.");
});

test("the button says what the press does", () => {
  const o = { effortOnly: false, toHost: "host-b", hostDown: false, count: 1 };
  assert.equal(runsOnButton("model", o), "Change model");
  assert.equal(runsOnButton("model", { ...o, effortOnly: true }), "Change effort");
  assert.equal(runsOnButton("provider", o), "Hand over");
  assert.equal(runsOnButton("provider", { ...o, count: 3 }), "Hand over 3 threads");
  assert.equal(runsOnButton("host", o), "Move to host-b and settle here");
  assert.equal(runsOnButton("host", { ...o, hostDown: true }), "Move");
});
