// V0.fast-thread-switch: the stream's flushes are paced so the owner's press renders first.
import { test } from "node:test";
import assert from "node:assert/strict";
import { MAX_WAIT_MS, OWNER_FIRST_MS, STREAM_FLUSH_MS, flushDelay, pressKey } from "../src/flush-pace.ts";

test("a quiet stream's update is applied at the next frame", () => {
  assert.equal(flushDelay({ lastFlush: 0, ownerAt: 0, queuedAt: 10_000 }, 10_000), 0);
  assert.equal(flushDelay({ lastFlush: 5_000, ownerAt: 0, queuedAt: 10_000 }, 10_000), 0);
});

test("a busy stream flushes at most every STREAM_FLUSH_MS", () => {
  assert.equal(flushDelay({ lastFlush: 10_000, ownerAt: 0, queuedAt: 10_020 }, 10_020), STREAM_FLUSH_MS - 20);
});

test("the owner's press goes first: the stream waits OWNER_FIRST_MS after it", () => {
  assert.equal(flushDelay({ lastFlush: 0, ownerAt: 10_000, queuedAt: 9_990 }, 10_010), OWNER_FIRST_MS - 10);
});

test("no update waits longer than MAX_WAIT_MS, whatever the owner presses", () => {
  // presses keep coming (the owner clicks on): the cap still lets the stream through
  assert.equal(flushDelay({ lastFlush: 0, ownerAt: 10_900, queuedAt: 10_000 }, 10_950), MAX_WAIT_MS - 950);
  assert.equal(flushDelay({ lastFlush: 0, ownerAt: 12_000, queuedAt: 10_000 }, 12_000), 0);
});

test("typing in a field is not a press that holds the stream back", () => {
  assert.equal(pressKey({ tagName: "TEXTAREA" } as unknown as EventTarget), false);
  assert.equal(pressKey({ tagName: "input" } as unknown as EventTarget), false);
  assert.equal(pressKey({ tagName: "DIV", isContentEditable: true } as unknown as EventTarget), false);
  assert.equal(pressKey({ tagName: "DIV", isContentEditable: false } as unknown as EventTarget), true);
  assert.equal(pressKey(null), true);
});
