// V0.fast-thread-switch: the frame that paints an opening leaves the stream's flush to the next frame, once.
import { test } from "node:test";
import assert from "node:assert/strict";
import { takeOpened, threadOpened } from "../src/app/flush-pace.ts";

/** A fake frame clock: run() runs the callbacks queued for the next frame, in order. */
function frames() {
  let q: (() => void)[] = [];
  return { frame: (f: () => void) => q.push(f), run: () => { const now = q; q = []; for (const f of now) f(); } };
}

test("with no opening the frame flushes", () => {
  takeOpened();
  assert.equal(takeOpened(), false);
});

test("a flush waiting in the frame that paints an opening goes to the next frame, once", () => {
  const c = frames();
  let held: boolean | undefined;
  c.frame(() => (held = takeOpened())); // the stream's flush, planned before the press
  threadOpened(c.frame);
  c.run();
  assert.equal(held, true);
  assert.equal(takeOpened(), false);
});

test("a flush planned after the opening's frame is not held back", () => {
  const c = frames();
  threadOpened(c.frame);
  c.run(); // the opening painted; no flush was waiting
  assert.equal(takeOpened(), false);
});
