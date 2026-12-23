// V0.mod-key-platform: a shortcut hint names the command key the way the platform does.
import { test } from "node:test";
import assert from "node:assert/strict";
import { mod } from "../src/app/modkey.ts";
import { splitTip } from "../src/ui/tooltip.ts";

test("V0.mod-key-platform: ⌘ on a Mac, Ctrl+ elsewhere, and a tooltip reads both as one key", () => {
  assert.equal(mod("K", true), "⌘K");
  assert.equal(mod("K", false), "Ctrl+K");
  assert.equal(mod("⏎", false), "Ctrl+⏎");
  assert.deepEqual(splitTip(`Search (${mod("K", false)})`).keys, ["Ctrl+K"]);
  assert.deepEqual(splitTip(`Search (${mod("K", true)})`).keys, ["⌘K"]);
});
