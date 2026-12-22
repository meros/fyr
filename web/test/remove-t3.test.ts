// SPEC V0.remove-t3 (#68): T3 adoption is removed from both fronts and the API client.
import { test } from "node:test";
import assert from "node:assert/strict";
import { filesMatching, sourceFiles } from "./source.ts";

test("V0.remove-t3: no front shows an Adopt from T3 entry and no client module reaches T3 adoption", () => {
  assert.ok(sourceFiles(/\.tsx?$/).length > 50, "the scan finds the client's files");
  assert.deepEqual(filesMatching(/Adopt from T3/i, /\.tsx?$/), [], "no label offers Adopt from T3 (desktop inbox, phone menu or anywhere)");
  assert.deepEqual(filesMatching(/AdoptDialog|\/t3\/candidates|t3\.adopt|T3Candidate|t3Candidates/, /\.tsx?$/), [], "no client module may reference T3 adoption");
});
