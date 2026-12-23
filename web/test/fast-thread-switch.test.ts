// V0.fast-thread-switch: a switch from one thread to another does not wait for a frame the browser never draws.
import { test } from "node:test";
import assert from "node:assert/strict";
import { paneTransition } from "../src/app/pane-transition.ts";

test("the pane transition's update ends without a frame (Chrome draws none while it runs)", async () => {
  const g = globalThis as { requestAnimationFrame?: unknown };
  const had = g.requestAnimationFrame;
  // As in Chrome during a transition's update: no frame comes.
  g.requestAnimationFrame = () => 0;
  try {
    let ran = false;
    let ended: Promise<void> | undefined;
    const doc = { startViewTransition: (update: () => Promise<void>) => (ended = update()) } as unknown as Document;
    paneTransition(() => (ran = true), doc);
    assert.equal(ran, true);
    const timeout = new Promise<string>((r) => setTimeout(() => r("held"), 200));
    assert.equal(await Promise.race([ended!.then(() => "done"), timeout]), "done");
  } finally {
    g.requestAnimationFrame = had;
  }
});

test("without the API the switch runs at once", () => {
  let ran = false;
  paneTransition(() => (ran = true), {} as Document);
  assert.equal(ran, true);
});
