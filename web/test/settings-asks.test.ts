// V0.settings-ia: what the confirmation dialog says before the presses in Settings that cannot be taken back and reach
// beyond this host's own small things.
import { test } from "node:test";
import assert from "node:assert/strict";
import { removeHostAsk } from "../src/settings/settings-asks.ts";

test("Remove a host names the host, says what ends, and its button is red and names the act", () => {
  const a = removeHostAsk("host-b");
  assert.equal(a.title, "Remove host-b?");
  assert.match(a.text!, /pairing ends forever: the link to host-b closes/);
  assert.equal(a.confirm, "Remove host");
  assert.equal(a.danger, true);
});

