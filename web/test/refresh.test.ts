// V0.refresh-2026: the foot strip's quota bar and the thread pane's opening.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { busiestShare, type Quota } from "../src/quota.ts";
import { paneTransitionOn } from "../src/pane-transition.ts";

const q = (windows?: { name: string; usedPct: number }[], extra: Partial<Quota> = {}): Quota => ({ profile: "claude", kind: "claude", windows, ...extra }) as Quota;

test("a quota chip's bar is its busiest window's share, clamped to 0..100", () => {
  assert.equal(busiestShare(q([{ name: "5 h", usedPct: 34 }, { name: "7 d", usedPct: 61.4 }])), 61);
  assert.equal(busiestShare(q([{ name: "5 h", usedPct: 130 }])), 100);
  assert.equal(busiestShare(q([{ name: "5 h", usedPct: -3 }])), 0);
});

test("a quota with only a balance or no data has no bar", () => {
  assert.equal(busiestShare(q(undefined, { balance: { amount: 50, currency: "USD" } } as Partial<Quota>)), null);
  assert.equal(busiestShare(q([])), null);
});

test("the pane fades only with the API and without reduced motion", () => {
  const api = { startViewTransition: () => undefined };
  assert.equal(paneTransitionOn(api, false), true);
  assert.equal(paneTransitionOn(api, true), false);
  assert.equal(paneTransitionOn({}, false), false);
  assert.equal(paneTransitionOn(undefined, false), false);
});

const css = readFileSync(new URL("../src/refresh.css", import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");

test("the quota bar is ink-muted at every level: never beam or signal (V0.calm-chrome)", () => {
  const bar = [...css.matchAll(/[^{}]*qmb[^{}]*\{([^}]*)\}/g)].map((m) => m[1]).join(";");
  assert.match(bar, /ink-muted/);
  assert.doesNotMatch(bar, /--(beam|signal)/);
});

test("the pane's motion stops under reduced motion", () => {
  assert.match(css, /prefers-reduced-motion:reduce\)\{::view-transition-group\(\*\)/);
});

test("the pane transition starts only from the list's click, the owner's own press (SPEC U26)", () => {
  const app = readFileSync(new URL("../src/app.tsx", import.meta.url), "utf8");
  const calls = [...app.matchAll(/paneTransition\(/g)].length;
  assert.equal(calls, 1, "one call site");
  assert.match(app, /onClick=\{\(id\) => \(route\.kind === "thread" && id === route\.id \? openThread\(id\) : paneTransition\(/);
});
