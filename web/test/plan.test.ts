import { test } from "node:test";
import assert from "node:assert/strict";
import { planLine, planShows, planView } from "../src/features/thread/plan.ts";
import { decodeThread } from "../src/api/decode.ts";
import type { PlanStepDTO } from "../src/state/types/thread.ts";

const s = (text: string, status: PlanStepDTO["status"]): PlanStepDTO => ({ text, status });

test("plan: the line names the step that runs and how far the list got", () => {
  const steps = [s("Read", "done"), s("Writing the fix", "active"), s("Test", "pending")];
  assert.equal(planLine(steps), "Step 2 of 3 · Writing the fix");
  assert.deepEqual(planView(steps), { done: 1, total: 3, current: steps[1] });
  // No step marked active: the first one not done is the current one.
  assert.equal(planLine([s("Read", "done"), s("Test", "pending")]), "Step 2 of 2 · Test");
  assert.equal(planLine([s("Read", "done"), s("Test", "done")]), "2 of 2 steps done");
  assert.equal(planLine([]), "");
  assert.equal(planLine(null), "");
});

test("plan: a finished list hides once the run ends", () => {
  const all = [s("Read", "done")];
  assert.equal(planShows(all, true), true);
  assert.equal(planShows(all, false), false);
  assert.equal(planShows([s("Read", "pending")], false), true);
  assert.equal(planShows([], true), false);
  assert.equal(planShows(undefined, true), false);
});

test("plan: decode keeps steps with text and reads an unknown status as pending", () => {
  const t = decodeThread({ id: "t", plan: [{ text: "A", status: "done" }, { status: "active" }, { text: "B", status: "odd" }, "x"] }, "h" as never);
  assert.deepEqual(t.plan, [s("A", "done"), s("B", "pending")]);
  assert.deepEqual(decodeThread({ id: "t" }, "h" as never).plan, []);
});
