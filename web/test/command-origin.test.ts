// V0.round-measure: a command a Round answer sends says origin "round"; the same command from the thread does not.
import { test } from "node:test";
import assert from "node:assert/strict";
import { commandOrigin, fromRound } from "../src/api/origin.ts";

test("only while a Round answer to that thread or goal runs", async () => {
  assert.equal(commandOrigin("thread.answer", "h1:t1", {}), undefined);
  let inside: unknown;
  let other: unknown;
  let goal: unknown;
  let seen: unknown;
  await fromRound(["h1:t1", "h1:g1", null], async () => {
    await Promise.resolve(); // an await before the command still counts
    inside = commandOrigin("thread.answer", "h1:t1", {});
    other = commandOrigin("thread.answer", "h1:t2", {});
    goal = commandOrigin("goal.finish", undefined, { id: "h1:g1" });
    seen = commandOrigin("thread.markSeen", "h1:t1", {});
  });
  assert.equal(inside, "round");
  assert.equal(other, undefined);
  assert.equal(goal, "round");
  assert.equal(seen, undefined, "the page's own read mark is no answer");
  assert.equal(commandOrigin("thread.answer", "h1:t1", {}), undefined, "over once the answer has its reply");
});

test("a refused answer ends the scope too", async () => {
  await assert.rejects(fromRound(["h1:t3"], () => Promise.reject(new Error("no"))));
  assert.equal(commandOrigin("action.run", "h1:t3", {}), undefined);
});
