// V0.state-glyphs: a moving thread's icon says what it does or waits for, from the host's codes.
import { test } from "node:test";
import assert from "node:assert/strict";
import { glyphOf } from "../src/ui/glyph.ts";
import { thread } from "./helpers.ts";

const working = (extra: object) => thread("t", "working", "working", { running: true, ...extra });
const waiting = (kind: string | undefined, extra: object = {}) => {
  const t = thread("t", "waiting", "working", extra);
  return { ...t, attention: { ...t.attention, kind } };
};

test("a working thread shows what its run does, from activityKind", () => {
  assert.equal(glyphOf(working({ activityKind: "thinking", activity: "Thinking" })), "thinking");
  assert.equal(glyphOf(working({ activityKind: "command", activity: "Build the web client" })), "command");
  assert.equal(glyphOf(working({ activityKind: "edit" })), "edit");
  assert.equal(glyphOf(working({ activityKind: "agent" })), "agent");
  assert.equal(glyphOf(working({ activityKind: "nonsense" })), "working");
});

test("a host from before activityKind: the line names the activity", () => {
  assert.equal(glyphOf(working({ activity: "Thinking" })), "thinking");
  assert.equal(glyphOf(working({ activity: "Running make test" })), "command");
  assert.equal(glyphOf(working({ activity: "Searching the web for x" })), "web");
  assert.equal(glyphOf(working({ activity: "Reading app.tsx" })), "read");
});

test("a working thread whose run has not begun is starting; one waiting for the host is the machine", () => {
  assert.equal(glyphOf(thread("t", "working", "working", { running: false })), "starting");
  assert.equal(glyphOf(working({ machineWait: { since: "2026-01-01T00:00:00Z", why: "memory pressure" } })), "machine");
});

test("a waiting thread shows what it waits for, from Attention.kind", () => {
  assert.equal(glyphOf(waiting("ci")), "ci");
  assert.equal(glyphOf(waiting("quota")), "quota");
  assert.equal(glyphOf(waiting("watch", { waits: [{ rule: "r1", text: "wakes 14:00", at: "2026-01-01T13:00:00Z" }] })), "timer");
  assert.equal(glyphOf(waiting("watch", { waits: [{ rule: "r1", text: "#12 lands" }] })), "watch");
  assert.equal(glyphOf(waiting("tasks", { tasks: [{ id: "b", status: "running", type: "local_bash", background: true }] })), "background");
  assert.equal(glyphOf(waiting("tasks", { tasks: [{ id: "a", status: "running", type: "local_agent" }] })), "agents");
  assert.equal(glyphOf(waiting("slot")), "queue");
  assert.equal(glyphOf(waiting("merging")), "merge");
  assert.equal(glyphOf(waiting("something-new")), "waiting");
});

test("a host from before Attention.kind: CI by its reason, a timer by its wait", () => {
  const ci = thread("t", "waiting", "working", {});
  assert.equal(glyphOf({ ...ci, attention: { ...ci.attention, reason: "Waiting for CI on #4" } }), "ci");
  assert.equal(glyphOf(waiting(undefined, { waits: [{ rule: "r", text: "wakes 9:00", at: "2026-01-01T08:00:00Z" }] })), "timer");
});

test("every other state keeps its state icon, and the status line reads the thread as it asks", () => {
  assert.equal(glyphOf(thread("t", "asking", "needs")), null);
  assert.equal(glyphOf(thread("t", "done", "seen")), null);
  assert.equal(glyphOf(thread("t", "done", "seen", { running: true, activityKind: "command" }), "working"), "command");
});
