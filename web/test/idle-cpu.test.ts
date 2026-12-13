// V0.idle-cpu: an idle window costs near no CPU. Nothing loops for ever by itself, except a spinner shown while a short
// operation of the owner's or the host's runs. A looping motion on rows (the state glyphs) kept an idle window busy.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";

const src = new URL("../src/", import.meta.url).pathname;
const strip = (s: string) => s.replace(/\/\*[\s\S]*?\*\//g, "");
const files = (readdirSync(src, { recursive: true }) as string[]).filter((f) => f.endsWith(".css"));

/** Spinners that loop while something runs and go away when it ends; each is an HTML box turned with a transform,
 *  which the compositor draws without the page's main thread. */
const SPINNERS = new Set([".spin", ".dbn-spin", ".ui-spin"]);

test("no animation loops for ever outside the spinners", () => {
  const loops: string[] = [];
  for (const f of files) {
    const css = strip(readFileSync(src + f, "utf8"));
    for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      if (!/\banimation(-iteration-count)?\s*:[^;]*\binfinite\b/.test(m[2])) continue;
      const sel = m[1].trim();
      if (!SPINNERS.has(sel)) loops.push(`${f}: ${sel}`);
    }
  }
  assert.deepEqual(loops, []);
});

test("the state glyphs move a few rounds, not for ever", () => {
  const css = strip(readFileSync(src + "glyphs.css", "utf8"));
  assert.match(css, /\.gl\{--gl-n:[1-5]\}/);
  assert.doesNotMatch(css, /infinite/);
});

test("the state copy is written 2 s after the load, then no more often than every few minutes", async () => {
  const { cacheSaveDelay, CACHE_SAVE_MS } = await import("../src/cache.ts");
  assert.equal(cacheSaveDelay(0, 1_000_000), 2000);
  assert.equal(cacheSaveDelay(1_000_000, 1_000_500), CACHE_SAVE_MS - 500);
  assert.equal(cacheSaveDelay(1_000_000, 1_000_000 + CACHE_SAVE_MS + 9), 2000);
  assert.ok(CACHE_SAVE_MS >= 60_000);
});

test("every loop and the state glyphs hold still while the owner is away", () => {
  const base = strip(readFileSync(src + "base.css", "utf8"));
  const rule = /([^{}]*)\{animation-play-state:paused!important\}/.exec(base);
  assert.ok(rule, "base.css pauses the loops under html[data-away]");
  const paused = rule[1].split(",").map((s) => s.trim().replace(/^html\[data-away\]\s+/, ""));
  for (const sel of [...SPINNERS, ".gl *", ".ui-dot.pulse"]) assert.ok(paused.includes(sel), `${sel} pauses while away`);
});

test("the away mark follows the focus and the page's visibility", async () => {
  const { installAway, isAway } = await import("../src/away.ts");
  const on: Record<string, () => void> = {};
  const doc = {
    hidden: false,
    focus: true,
    hasFocus() {
      return this.focus;
    },
    documentElement: { dataset: {} as Record<string, string> },
    addEventListener: (k: string, f: () => void) => (on[k] = f),
    removeEventListener: (k: string) => delete on[k],
  };
  const win = { addEventListener: (k: string, f: () => void) => (on[k] = f), removeEventListener: (k: string) => delete on[k] };
  const stop = installAway(doc as never, win as never);
  assert.equal("away" in doc.documentElement.dataset, false);
  doc.focus = false;
  on.blur();
  await new Promise((r) => setTimeout(r, 1));
  assert.equal("away" in doc.documentElement.dataset, true);
  doc.focus = true;
  on.focus();
  assert.equal("away" in doc.documentElement.dataset, false);
  doc.hidden = true;
  on.visibilitychange();
  assert.equal("away" in doc.documentElement.dataset, true);
  assert.equal(isAway({ hidden: false, hasFocus: () => true }), false);
  stop();
  assert.deepEqual(Object.keys(on), []);
});

// V0.idle-cpu-away: a window the owner is not in rebuilds its lists at most every few seconds and reads the load rarely.
test("while away, updates wait a few seconds and the load is read rarely", async () => {
  const { AWAY_FLUSH_MS, AWAY_POLL_MS } = await import("../src/away.ts");
  assert.ok(AWAY_FLUSH_MS >= 5000);
  assert.ok(AWAY_POLL_MS >= 30_000);
  const load = strip(readFileSync(src + "load-ui.tsx", "utf8"));
  assert.match(load, /isAway\(\)/, "load-ui skips polls while away");
  assert.match(load, /addEventListener\("focus", onVisible\)/, "the focus coming back reads the load");
  const list = strip(readFileSync(src + "still-list-ui.ts", "utf8"));
  assert.match(list, /if \(m\.still \|\| isAway\(\)\) return;/, "the list plays no motion while away");
});

