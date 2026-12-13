// V0.fast-thread-switch: a thread that opens draws before the stream's waiting updates.
import { test } from "node:test";
import assert from "node:assert/strict";
import { OPEN_FIRST_MS, flushDelay } from "../src/flush-pace.ts";

test("with no opening the stream's updates are applied at the next frame", () => {
  assert.equal(flushDelay(10_000, 0), 0);
  assert.equal(flushDelay(10_000, 10_000 - OPEN_FIRST_MS), 0);
});

test("a thread that just opened holds the stream back OPEN_FIRST_MS, no longer", () => {
  assert.equal(flushDelay(10_010, 10_000), OPEN_FIRST_MS - 10);
  assert.equal(flushDelay(10_000 + OPEN_FIRST_MS + 1, 10_000), 0);
});
