// V0.fast-thread-switch: the frame that paints an opening leaves the stream's flush to the next frame, once.
import { test } from "node:test";
import assert from "node:assert/strict";
import { takeOpened, threadOpened } from "../src/flush-pace.ts";

test("with no opening the frame flushes", () => {
  takeOpened();
  assert.equal(takeOpened(), false);
});

test("an opening holds back one frame's flush, not more", () => {
  threadOpened();
  assert.equal(takeOpened(), true);
  assert.equal(takeOpened(), false);
});
