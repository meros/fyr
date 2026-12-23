import { test } from "node:test";
import assert from "node:assert/strict";
import { repoKey, targetLabel } from "../src/features/changes/targets.ts";

test("V0.board-view: a repo target is its project's name, else owner/name", () => {
  assert.equal(repoKey("git@github.com:Acme/Deploy.git"), "github.com/acme/deploy");
  assert.equal(repoKey("https://github.com/acme/deploy/"), "github.com/acme/deploy");
  assert.equal(targetLabel("repo:github.com/acme/deploy", { name: "Deploy", repo: "git@github.com:acme/deploy.git" }), "Deploy");
  assert.equal(targetLabel("repo:github.com/acme/deploy", { name: "Web", repo: "git@github.com:acme/web.git" }), "acme/deploy");
  assert.equal(targetLabel("repo:github.com/acme/deploy"), "acme/deploy");
  assert.equal(targetLabel("host:lab"), "host:lab");
});
