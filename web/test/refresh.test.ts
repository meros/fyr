// V0.refresh-2026: the foot strip's quota bar and the thread pane's opening.
import { test } from "node:test";
import assert from "node:assert/strict";
import { cssRules, declaration, filesMatching, selectorParts } from "./source.ts";
import { busiestShare, type Quota } from "../src/features/providers/quota.ts";
import { paneTransitionOn } from "../src/app/pane-transition.ts";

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

test("the quota bar is ink-muted at every level: never beam or signal (V0.calm-chrome)", () => {
  const bar = cssRules().filter((r) => /\.qmb\b/.test(r.selector));
  assert.ok(bar.length > 0, "the quota bar has its rules");
  assert.ok(bar.some((r) => /ink-muted/.test(r.body)), "the bar is drawn in ink-muted");
  for (const r of bar) assert.doesNotMatch(r.body, /--(beam|signal)/, r.selector);
});

test("the pane's motion stops under reduced motion", () => {
  const still = cssRules().filter((r) => /prefers-reduced-motion:\s*reduce/.test(r.media ?? "") && selectorParts(r.selector).includes("::view-transition-group(*)"));
  assert.ok(
    still.some((r) => /animation:\s*none/.test(r.body)),
    "every view transition group stops animating under reduced motion",
  );
});

test("the pane transition starts only from the list's click, the owner's own press (SPEC U26)", () => {
  const callers = filesMatching(/\bpaneTransition\(/).filter((f) => f !== declaration("paneTransition").path);
  assert.deepEqual(callers, [declaration("DesktopApp").path], "the desktop shell is the one caller");
  const app = declaration("DesktopApp").code;
  assert.equal(app.match(/\bpaneTransition\(/g)?.length, 1, "one call site");
  assert.match(app, /onClick=\{\(id\) => \(route\.kind === "thread" && id === route\.id \? openThread\(id\) : paneTransition\(/, "in the list's onClick");
});
