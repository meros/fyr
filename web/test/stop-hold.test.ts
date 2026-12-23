import { test } from "node:test";
import assert from "node:assert/strict";
import { STOP_HOLD_MS, createStopHold, phoneShowsStop } from "../src/features/thread/send-guard.ts";

// V0.stop-after-send (1): for a moment after a send, Stop is held on that thread, so a second tap on the phone's
// Send (which Stop replaces once the field is empty) or an Esc Esc after Enter does not stop the run.
test("V0.stop-after-send: Stop is held on the thread for a moment after a send", () => {
  const h = createStopHold();
  assert.equal(h.held("t1", 1000), false, "nothing sent: Stop is free");
  h.sent("t1", 1000);
  assert.equal(h.held("t1", 1000), true);
  assert.equal(h.held("t1", 1000 + 2600), true, "the unmeant Stop came 2.6 s after its send");
  assert.equal(h.held("t2", 1000 + 100), false, "only the thread that was sent to");
  assert.equal(h.held("t1", 1000 + STOP_HOLD_MS), false, "Stop comes back after the hold");
  assert.equal(h.left("t1", 1000 + 1000), STOP_HOLD_MS - 1000);
  assert.equal(h.left("t1", 1000 + STOP_HOLD_MS + 1), 0);
});

test("V0.stop-after-send: the phone keeps Send in place while Stop is held", () => {
  assert.equal(phoneShowsStop({ running: true, empty: true, held: false }), true);
  assert.equal(phoneShowsStop({ running: true, empty: true, held: true }), false, "just sent: Send stays under the thumb");
  assert.equal(phoneShowsStop({ running: true, empty: false, held: false }), false);
  assert.equal(phoneShowsStop({ running: false, empty: true, held: false }), false);
});
