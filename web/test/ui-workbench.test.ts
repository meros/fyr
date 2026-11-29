import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const web = new URL("..", import.meta.url).pathname;

test("build-workbench produces a self-contained HTML page with all skins and component styles", (t) => {
  const dir = mkdtempSync(join(tmpdir(), "fyr-workbench-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const out = join(dir, "workbench.html");
  execFileSync(process.execPath, [join(web, "scripts/build-workbench.mjs"), "--out", out], { stdio: "pipe" });

  const html = readFileSync(out, "utf8");
  assert.ok(html.startsWith("<!doctype html>"));
  assert.ok(html.includes(".ui-btn"));
  assert.ok(html.includes(".ui-tpick"));
  assert.ok(html.includes('[data-skin="ceramic"]'));
  assert.ok(html.includes('[data-skin="aurora"]'));
  assert.ok(html.includes("Themeable Component Library"));
});
